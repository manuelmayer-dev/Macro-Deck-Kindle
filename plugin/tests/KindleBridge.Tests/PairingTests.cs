using System.Net.Sockets;
using System.Text;
using System.Text.Json;
using NUnit.Framework;
using Serilog;

namespace KindleBridge.Tests;

[TestFixture]
public sealed class PairingTests
{
	private const string Token = "long-secret-token";

	[Test]
	public async Task The_right_code_hands_the_kindle_the_token()
	{
		var events = new CodeCapture();
		await using var server = Start(events);
		using var kindle = await Connect(server);

		await kindle.SendAsync(new { type = "pair", name = "Kindle" });
		Assert.That((await kindle.ReadAsync()).GetProperty("type").GetString(), Is.EqualTo("pairing"));
		await kindle.SendAsync(new { type = "pairCode", code = events.Code });
		var answer = await kindle.ReadAsync();

		Assert.Multiple(() =>
		{
			Assert.That(answer.GetProperty("type").GetString(), Is.EqualTo("paired"));
			Assert.That(answer.GetProperty("token").GetString(), Is.EqualTo(Token));
			Assert.That(events.Closed, Is.True);
		});
	}

	[Test]
	public async Task Wrong_codes_never_reveal_the_token()
	{
		var events = new CodeCapture();
		await using var server = Start(events);
		using var kindle = await Connect(server);
		await kindle.SendAsync(new { type = "pair", name = "Kindle" });
		await kindle.ReadAsync();

		var answers = new List<string?>();
		for (var i = 0; i < KindlePairing.MaxAttemptsPerCode; i++)
		{
			await kindle.SendAsync(new { type = "pairCode", code = "000000" == events.Code ? "111111" : "000000" });
			var answer = await kindle.ReadAsync();
			answers.Add(answer.GetProperty("type").GetString());
			Assert.That(answer.TryGetProperty("token", out _), Is.False);
		}

		Assert.That(answers, Is.All.EqualTo("pairFailed"));
	}

	[Test]
	public void Pairing_starts_are_rate_limited_per_minute()
	{
		var now = DateTimeOffset.UnixEpoch;
		var pairing = new KindlePairing(() => now);

		var codes = Enumerable.Range(0, KindlePairing.MaxPairingsPerWindow + 1).Select(_ => pairing.StartCode()).ToList();
		now += KindlePairing.Window + TimeSpan.FromSeconds(1);

		Assert.Multiple(() =>
		{
			Assert.That(codes.Take(KindlePairing.MaxPairingsPerWindow), Has.All.Matches<string?>(code => code is { Length: 6 }));
			Assert.That(codes[^1], Is.Null);
			Assert.That(pairing.StartCode(), Is.Not.Null);
		});
	}

	[Test]
	public void Discovery_answers_a_discover_request_and_ignores_anything_else()
	{
		var answer = KindleDiscovery.Answer(Encoding.UTF8.GetBytes("{\"type\":\"discover\"}"), "Desk", 8197);
		using var json = JsonDocument.Parse(answer);

		Assert.Multiple(() =>
		{
			Assert.That(json.RootElement.GetProperty("name").GetString(), Is.EqualTo("Desk"));
			Assert.That(json.RootElement.GetProperty("port").GetInt32(), Is.EqualTo(8197));
			Assert.That(KindleDiscovery.Answer(Encoding.UTF8.GetBytes("{\"type\":\"hello\"}"), "Desk", 8197), Is.Empty);
			Assert.That(KindleDiscovery.Answer(Encoding.UTF8.GetBytes("not json"), "Desk", 8197), Is.Empty);
		});
	}

	private static KindleServer Start(IKindleEvents events)
	{
		var server = new KindleServer(new LoggerConfiguration().CreateLogger(), events, Token);
		server.Start(0);
		return server;
	}

	private static async Task<LineClient> Connect(KindleServer server)
	{
		var client = new LineClient();
		await client.ConnectAsync(server.LocalPort);
		return client;
	}

	private sealed class CodeCapture : IKindleEvents
	{
		public string Code { get; private set; } = string.Empty;
		public bool Closed { get; private set; }

		public Task<IAsyncDisposable?> ShowPairingCodeAsync(string kindleName, string code)
		{
			Code = code;
			return Task.FromResult<IAsyncDisposable?>(new Closer(this));
		}

		public Task OnConnectedAsync(KindleConnection connection)
		{
			return Task.CompletedTask;
		}

		public Task OnInputAsync(KindleConnection connection, KindleMessage message)
		{
			return Task.CompletedTask;
		}

		public Task OnBatteryAsync(KindleConnection connection, KindleMessage message)
		{
			return Task.CompletedTask;
		}

		public Task OnRotateAsync(KindleConnection connection)
		{
			return Task.CompletedTask;
		}

		public Task OnNavigateAsync(KindleConnection connection, KindleMessage message)
		{
			return Task.CompletedTask;
		}

		public Task OnDisconnectedAsync(KindleConnection connection)
		{
			return Task.CompletedTask;
		}

		private sealed class Closer(CodeCapture owner) : IAsyncDisposable
		{
			public ValueTask DisposeAsync()
			{
				owner.Closed = true;
				return ValueTask.CompletedTask;
			}
		}
	}

	private sealed class LineClient : IDisposable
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
			await _client.GetStream().WriteAsync(Encoding.UTF8.GetBytes(JsonSerializer.Serialize(message) + "\n"));
		}

		public async Task<JsonElement> ReadAsync()
		{
			using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(5));
			var line = await _reader.ReadLineAsync(timeout.Token);
			return JsonDocument.Parse(line!).RootElement.Clone();
		}

		public void Dispose()
		{
			_client.Dispose();
		}
	}
}
