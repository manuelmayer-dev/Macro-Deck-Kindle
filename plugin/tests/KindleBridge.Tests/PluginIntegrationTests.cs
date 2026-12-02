using System.Net.Sockets;
using System.Text;
using System.Text.Json;
using MacroDeck.Plugin.Testing;
using MacroDeck.Plugin.Testing.Fakes;
using MacroDeck.Sdk.Actions;
using MacroDeck.Sdk.Batteries;
using MacroDeck.Sdk.Devices;
using MacroDeck.Sdk.Layouts;
using NUnit.Framework;
using Serilog;

namespace KindleBridge.Tests;

[TestFixture]
public sealed class PluginIntegrationTests
{
	private static PluginTestHarness CreateHarness()
	{
		return PluginTestHarness.Create(builder => builder
			.UseLocalization(Strings.LocalizationCatalog)
			.RegisterIntegration<PluginIntegration>());
	}

	[Test]
	public async Task The_plugin_builds_and_initializes()
	{
		await using var harness = CreateHarness();

		Assert.DoesNotThrowAsync(harness.InitializeIntegrationsAsync);
	}

	[TestCase(4, 3, false, 190)]
	[TestCase(4, 3, true, 140)]
	[TestCase(2, 5, false, 120)]
	[TestCase(3, 4, true, 186)]
	public void Keys_are_square_and_fit_below_the_status_bar_in_either_orientation(
		int rows,
		int columns,
		bool landscape,
		int expectedSide)
	{
		var grid = PluginIntegration.LayoutFor("kindle-test", rows, columns, landscape).PrimaryGrid!.Grid!;
		var (areaWidth, areaHeight) = KindleProtocol.KeyArea(landscape);

		Assert.Multiple(() =>
		{
			Assert.That(grid.KeySize, Is.EqualTo(new LayoutKeySize(expectedSide, expectedSide)));
			Assert.That(grid.Columns * grid.KeySize!.Width, Is.LessThanOrEqualTo(areaWidth));
			Assert.That(grid.Rows * grid.KeySize!.Height, Is.LessThanOrEqualTo(areaHeight));
			Assert.That(grid.KeyImages!.Encoding, Is.EqualTo(KeyImageEncodings.Png));
			Assert.That(grid.RowsLocked || grid.ColumnsLocked, Is.False);
		});
	}
}

[TestFixture]
public sealed class KindleRoundTripTests
{
	private const string Token = "secret-token";
	private const string KindleId = "G090WF0600000000";

	private FakeDeviceProviderContext _context = null!;
	private FakeBatteryProviderContext _batteries = null!;
	private PluginIntegration _integration = null!;
	private KindleServer _server = null!;

	[SetUp]
	public async Task SetUp()
	{
		var logger = new LoggerConfiguration().CreateLogger();
		_context = new FakeDeviceProviderContext
		{
			KeyImageFormat = new LayoutKeyImageFormat { Encoding = KeyImageEncodings.Png }
		};
		_integration = new PluginIntegration(logger);
		await _integration.InitializeAsync(_context);
		_batteries = new FakeBatteryProviderContext();
		await _integration.InitializeAsync(_batteries);
		_server = new KindleServer(logger, _integration, Token);
		_server.Start(0);
	}

	[TearDown]
	public async Task TearDown()
	{
		await _server.DisposeAsync();
		await _integration.DisposeAsync();
	}

	[Test]
	public async Task A_wrong_token_is_refused_and_registers_nothing()
	{
		using var kindle = await ConnectAsync("wrong");

		var answer = await kindle.ReadAsync();

		Assert.Multiple(() =>
		{
			Assert.That(answer.GetProperty("type").GetString(), Is.EqualTo("error"));
			Assert.That(_context.Devices, Is.Empty);
		});
	}

	[Test]
	public async Task Key_pictures_reach_the_kindle_and_a_tap_presses_and_releases_the_widget()
	{
		using var kindle = await ConnectAsync(Token);
		Assert.That((await kindle.ReadAsync()).GetProperty("type").GetString(), Is.EqualTo("welcome"));
		await kindle.ReadUntilAsync("layout");
		await WaitUntilAsync(() => _context.IsOnline(KindleId));

		var session = await _context.OpenSession(_integration, KindleId);
		session.PushSurface(Surface(1, "button-a", 1, 2));
		session.PushKeyImage(new DeviceKeyImage
		{
			Row = 2, Column = 1, Revision = 1, ContentType = "image/png", Content = new byte[] { 1, 2, 3 }
		});

		var widgets = await kindle.ReadUntilAsync("widgets");
		while (widgets.GetProperty("widgets").GetArrayLength() == 0)
		{
			widgets = await kindle.ReadUntilAsync("widgets");
		}

		var key = await kindle.ReadUntilAsync("key");
		await kindle.SendAsync(new { type = "press", row = 2, column = 1 });
		await WaitUntilAsync(() => session.Interactions.Count == 1);

		// A press that navigates rebuilds the surface before the finger lifts.
		session.PushSurface(Surface(2, "button-b", 1, 2));
		await kindle.SendAsync(new { type = "release", row = 2, column = 1 });
		await WaitUntilAsync(() => session.Interactions.Count == 2);

		Assert.Multiple(() =>
		{
			Assert.That(key.GetProperty("png").GetString(), Is.EqualTo(Convert.ToBase64String(new byte[] { 1, 2, 3 })));
			Assert.That(widgets.GetProperty("widgets")[0].GetProperty("row").GetInt32(), Is.EqualTo(2));
			Assert.That(widgets.GetProperty("widgets")[0].GetProperty("column").GetInt32(), Is.EqualTo(1));
			Assert.That(session.Interactions[0].Kind, Is.EqualTo(DeviceInteractionKind.Press));
			Assert.That(session.Interactions[0].Target.WidgetId, Is.EqualTo("button-a"));
			Assert.That(session.Interactions[1].Kind, Is.EqualTo(DeviceInteractionKind.Release));
			Assert.That(session.Interactions[1].Target.WidgetId, Is.EqualTo("button-a"));
		});
	}

	[Test]
	public async Task A_disconnected_kindle_goes_offline()
	{
		var kindle = await ConnectAsync(Token);
		await kindle.ReadAsync();
		await WaitUntilAsync(() => _context.IsOnline(KindleId));

		kindle.Dispose();

		await WaitUntilAsync(() => !_context.IsOnline(KindleId));
		Assert.That(_context.AssignedIdOf(KindleId), Is.Not.Null);
	}

	[Test]
	public async Task Rotating_keeps_one_device_and_reopens_it_with_the_turned_layout()
	{
		using var kindle = await ConnectAsync(Token);
		await kindle.ReadUntilAsync("layout");
		await WaitUntilAsync(() => _context.IsOnline(KindleId));
		var deviceId = _context.AssignedIdOf(KindleId);

		await kindle.SendAsync(new { type = "rotate" });
		var layout = await kindle.ReadUntilAsync("layout");
		await WaitUntilAsync(() => _context.Calls.Any(call => call.Kind == DeviceProviderCallKind.Unregister));
		await WaitUntilAsync(() => _context.IsOnline(KindleId));

		Assert.Multiple(() =>
		{
			Assert.That(layout.GetProperty("landscape").GetBoolean(), Is.True);
			Assert.That(_context.Devices, Has.Count.EqualTo(1));
			Assert.That(_context.AssignedIdOf(KindleId), Is.EqualTo(deviceId));
		});
	}

	[Test]
	public async Task The_orientation_action_turns_the_connected_kindle()
	{
		using var kindle = await ConnectAsync(Token);
		await kindle.ReadUntilAsync("layout");
		await WaitUntilAsync(() => _context.IsOnline(KindleId));
		var action = _integration.Actions.Single(definition => definition.Id == "set-orientation");

		var result = await action.CreateExecutor().ExecuteAsync(new ActionExecutionContext
		{
			Parameters = new Dictionary<string, object> { ["orientation"] = "landscape" }
		});
		var layout = await kindle.ReadUntilAsync("layout");

		Assert.Multiple(() =>
		{
			Assert.That(result.Status, Is.EqualTo(ActionResultStatus.Succeeded));
			Assert.That(layout.GetProperty("landscape").GetBoolean(), Is.True);
		});
	}

	[Test]
	public async Task The_front_light_action_succeeds_only_once_the_kindle_confirms()
	{
		using var kindle = await ConnectAsync(Token);
		await kindle.ReadUntilAsync("layout");
		await WaitUntilAsync(() => _context.IsOnline(KindleId));
		var action = _integration.Actions.Single(definition => definition.Id == "set-frontlight");

		var running = action.CreateExecutor().ExecuteAsync(new ActionExecutionContext
		{
			Parameters = new Dictionary<string, object> { ["mode"] = "set", ["level"] = 40d }
		});
		var request = await kindle.ReadUntilAsync("frontlight");
		await kindle.SendAsync(new
		{
			type = "frontlightResult", requestId = request.GetProperty("requestId").GetString(), ok = true, level = 40
		});
		var result = await running;

		Assert.Multiple(() =>
		{
			Assert.That(request.GetProperty("mode").GetString(), Is.EqualTo("set"));
			Assert.That(request.GetProperty("level").GetInt32(), Is.EqualTo(40));
			Assert.That(result.Status, Is.EqualTo(ActionResultStatus.Succeeded));
		});
	}

	[Test]
	public async Task The_front_light_action_fails_when_the_kindle_never_answers()
	{
		using var kindle = await ConnectAsync(Token);
		await kindle.ReadUntilAsync("layout");
		await WaitUntilAsync(() => _context.IsOnline(KindleId));
		var action = _integration.Actions.Single(definition => definition.Id == "set-frontlight");

		var result = await action.CreateExecutor().ExecuteAsync(new ActionExecutionContext
		{
			Parameters = new Dictionary<string, object> { ["mode"] = "off" }
		});

		Assert.That(result.Status, Is.Not.EqualTo(ActionResultStatus.Succeeded));
	}

	[Test]
	public async Task The_kindle_battery_is_published_and_stays_listed_as_disconnected()
	{
		var kindle = await ConnectAsync(Token);
		await kindle.ReadAsync();
		await kindle.SendAsync(new { type = "battery", level = 41, state = "Charging" });
		await WaitUntilAsync(() => _batteries.Devices.Count == 1);
		var published = _batteries.Devices.Values.Single();

		kindle.Dispose();
		await WaitUntilAsync(() => !_batteries.Devices.Values.Single().IsConnected);

		Assert.Multiple(() =>
		{
			Assert.That(published.LevelPercent, Is.EqualTo(41));
			Assert.That(published.ChargeState, Is.EqualTo(BatteryChargeState.Charging));
			Assert.That(published.Kind, Is.EqualTo(BatteryDeviceKinds.Tablet));
			Assert.That(published.Id, Does.Not.Contain(KindleId));
			Assert.That(_batteries.Devices.Values.Single().LevelPercent, Is.EqualTo(41));
			Assert.That(_batteries.RemovedIds, Is.Empty);
		});
	}

	private static DeviceSurface Surface(long revision, string widgetId, int x, int y)
	{
		return new DeviceSurface
		{
			Revision = revision,
			Layout = new DeviceSurfaceLayout { Rows = 4, Columns = 3 },
			Widgets =
			[
				new DeviceSurfaceWidget
				{
					Id = widgetId,
					Type = "ActionButton",
					PositionX = x,
					PositionY = y,
					Width = 1,
					Height = 1,
					SupportedInteractions = [DeviceInteractionKind.Press, DeviceInteractionKind.Release]
				}
			]
		};
	}

	private async Task<FakeKindle> ConnectAsync(string token)
	{
		var kindle = new FakeKindle();
		await kindle.ConnectAsync(_server.LocalPort);
		await kindle.SendAsync(new { type = "hello", token, id = KindleId, name = "Kindle", model = "KT4" });
		return kindle;
	}

	private static async Task WaitUntilAsync(Func<bool> condition)
	{
		var deadline = DateTime.UtcNow.AddSeconds(5);
		while (!condition())
		{
			if (DateTime.UtcNow > deadline)
			{
				Assert.Fail("Condition not met in time");
			}

			await Task.Delay(20);
		}
	}

	private sealed class FakeKindle : IDisposable
	{
		private readonly TcpClient _client = new();
		private StreamReader _reader = null!;

		public async Task ConnectAsync(int port)
		{
			await _client.ConnectAsync("127.0.0.1", port);
			_reader = new StreamReader(_client.GetStream(), Encoding.UTF8);
		}

		public async Task SendAsync(object message)
		{
			var bytes = Encoding.UTF8.GetBytes(JsonSerializer.Serialize(message) + "\n");
			await _client.GetStream().WriteAsync(bytes);
		}

		public async Task<JsonElement> ReadAsync()
		{
			using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(5));
			var line = await _reader.ReadLineAsync(timeout.Token);
			return JsonDocument.Parse(line!).RootElement.Clone();
		}

		public async Task<JsonElement> ReadUntilAsync(string type)
		{
			while (true)
			{
				var message = await ReadAsync();
				if (message.GetProperty("type").GetString() == type)
				{
					return message;
				}
			}
		}

		public void Dispose()
		{
			_client.Dispose();
		}
	}
}

[TestFixture]
public sealed class LocalizationTests
{
	[Test]
	public void The_catalog_is_scoped_to_the_plugin_id()
	{
		Assert.That(Strings.LocalizationCatalog.Scope, Is.EqualTo("plugin:com.suchbyte.kindle-bridge"));
	}

	[Test]
	public void Every_key_the_default_culture_declares_resolves_to_text()
	{
		foreach (var key in Strings.LocalizationCatalog.KeysOf("en"))
		{
			Assert.That(Strings.LocalizationCatalog.TryGetTemplate("en", key, out var text), Is.True);
			Assert.That(text, Is.Not.Empty);
		}
	}
}
