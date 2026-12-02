using System.Collections.Concurrent;
using System.Security.Cryptography;
using System.Text;
using MacroDeck.Sdk;
using MacroDeck.Sdk.Actions;
using MacroDeck.Sdk.Batteries;
using MacroDeck.Sdk.ConfigFlow;
using MacroDeck.Sdk.Decks;
using MacroDeck.Sdk.Devices;
using MacroDeck.Sdk.Layouts;
using Serilog;

namespace KindleBridge;

public sealed class PluginIntegration
	: IPluginIntegration,
		IConfigFlowProvider,
		ILayoutProvider,
		IDeviceProvider,
		IBatteryProvider,
		IKindleEvents,
		IAsyncDisposable
{
	public const int Port = 8197;

	private readonly ILogger _logger;
	private readonly ConcurrentDictionary<string, KindleDevice> _devices = new(StringComparer.Ordinal);
	private readonly SemaphoreSlim _serverGate = new(1, 1);
	private KindleServer? _server;
	private KindleDiscovery? _discovery;
	private IIntegrationContext? _context;
	private string? _serverToken;
	private ILayoutProviderContext? _layoutContext;
	private IDeviceProviderContext? _deviceContext;
	private IBatteryProviderContext? _batteryContext;
	private string _batteryKey = string.Empty;
	private IDeckNavigator? _deck;
	// Some hosts drop a plugin's device origin and navigate every client instead; once seen, swipes stop.
	private bool _navigationBroadcasts;

	public PluginIntegration(ILogger logger)
	{
		_logger = logger.ForContext<PluginIntegration>();
		Actions = [new SetOrientationAction(this), new SetFrontlightAction(this)];
	}

	public IReadOnlyList<IActionDefinition> Actions { get; }

	public string ProviderName => "Kindle";

	public bool AllowsMultipleConfigurations => false;

	public IConfigFlow CreateConfigFlow()
	{
		return new KindleSetupFlow();
	}

	public async Task InitializeAsync(IIntegrationContext context)
	{
		_deck = context.Deck;
		_context = context;
		var entries = await context.Config.GetEntriesAsync();
		var entry = entries.Count > 0 ? entries[0] : null;
		var token = entry is null ? null : await context.Config.GetSecretAsync(entry.Id, KindleSetupFlow.TokenKey);
		if (string.IsNullOrEmpty(token))
		{
			_logger.Warning("No pairing token configured, Kindles cannot connect until setup is completed");
			return;
		}

		// The token is a secret only this plugin and its Kindles know, and it survives restarts.
		_batteryKey = token;

		await _serverGate.WaitAsync();
		try
		{
			if (_server is not null && _serverToken == token)
			{
				return;
			}

			if (_server is not null)
			{
				await _server.DisposeAsync();
			}

			_server = new KindleServer(_logger, this, token);
			_server.Start(Port);
			_serverToken = token;
			_discovery ??= new KindleDiscovery(_logger, Port);
			if (_discovery.IsStarted is false)
			{
				_discovery.Start();
			}
		}
		finally
		{
			_serverGate.Release();
		}
	}

	public async Task ShutdownAsync()
	{
		await _serverGate.WaitAsync();
		try
		{
			if (_server is not null)
			{
				await _server.DisposeAsync();
				_server = null;
				_serverToken = null;
			}

			if (_discovery is not null)
			{
				await _discovery.DisposeAsync();
				_discovery = null;
			}
		}
		finally
		{
			_serverGate.Release();
		}
	}

	public async ValueTask DisposeAsync()
	{
		// The host may still call ShutdownAsync after disposal, so the gate stays usable.
		await ShutdownAsync();
	}

	// One layout per Kindle, so each can have its own grid and orientation without a second device.
	public static LayoutDescriptor LayoutFor(string layoutId, int rows, int columns, bool landscape)
	{
		var (keyWidth, keyHeight) = KindleProtocol.KeySize(rows, columns, landscape);
		return new LayoutDescriptor(
			layoutId,
			landscape ? "Kindle (landscape)" : "Kindle (portrait)",
			[
				new LayoutRegion
				{
					Id = "keys",
					Kind = LayoutRegionKinds.Grid,
					Grid = new LayoutGrid
					{
						Rows = rows,
						Columns = columns,
						IsConfigurable = true,
						MinRows = 1,
						MaxRows = KindleProtocol.MaxGridSize,
						MinColumns = 1,
						MaxColumns = KindleProtocol.MaxGridSize,
						KeySize = new LayoutKeySize(keyWidth, keyHeight),
						KeyImages = new LayoutKeyImageFormat { Encoding = KeyImageEncodings.Png }
					}
				}
			],
			new LayoutCapabilities
			{
				Visuals = new LayoutVisualCapabilities
				{
					StaticIcons = true,
					Borders = true,
					BackgroundColors = true,
					TextLabels = true,
					CornerRadius = true,
					ScreenSavers = false,
					// E-ink needs hundreds of milliseconds per refresh, so faster updates only queue up.
					MaxUpdatesPerSecond = 2
				}
			});
	}

	// Layout ids are visible to other plugins, so they carry a hash rather than the Kindle serial.
	private static string LayoutIdOf(string kindleId)
	{
		return "kindle-" + Convert.ToHexStringLower(SHA256.HashData(Encoding.UTF8.GetBytes(kindleId)).AsSpan(0, 6));
	}

	private static LayoutDescriptor LayoutOf(KindleDevice device)
	{
		return LayoutFor(LayoutIdOf(device.Id), device.Rows, device.Columns, device.Landscape);
	}

	public async Task InitializeAsync(ILayoutProviderContext context, CancellationToken cancellationToken = default)
	{
		_layoutContext = context;
		foreach (var device in _devices.Values)
		{
			await RegisterLayoutAsync(device, cancellationToken);
		}
	}

	public IReadOnlyList<LayoutDescriptor> GetLayouts()
	{
		return _devices.Values.Select(LayoutOf).ToList();
	}

	private async Task<string?> RegisterLayoutAsync(KindleDevice device, CancellationToken cancellationToken)
	{
		if (_layoutContext is null)
		{
			return null;
		}

		try
		{
			var registration = await _layoutContext.RegisterLayoutAsync(LayoutOf(device), cancellationToken);
			return registration.LayoutId;
		}
		catch (Exception exception) when (exception is not OperationCanceledException)
		{
			_logger.Warning(exception, "Registering the Kindle layout failed");
			return null;
		}
	}

	public async Task InitializeAsync(IBatteryProviderContext context, CancellationToken cancellationToken = default)
	{
		_batteryContext = context;
		var known = _devices.Values.Select(device => device.Battery).OfType<BatteryDevice>().ToList();
		if (known.Count > 0)
		{
			await context.PublishAsync(known, cancellationToken);
		}
	}

	Task IBatteryProvider.ShutdownAsync(CancellationToken cancellationToken)
	{
		_batteryContext = null;
		return Task.CompletedTask;
	}

	public async Task OnBatteryAsync(KindleConnection connection, KindleMessage message)
	{
		var device = _devices.GetOrAdd(connection.Id, id => new KindleDevice(id));
		device.Battery = new BatteryDevice
		{
			Id = BatteryId(connection.Id),
			Name = connection.Name,
			Kind = BatteryDeviceKinds.Tablet,
			LevelPercent = message.Level,
			ChargeState = ChargeState(message.State),
			IsConnected = true
		};
		await PublishBatteryAsync(device.Battery);
	}

	public static BatteryChargeState ChargeState(string? state)
	{
		return state?.Trim().ToLowerInvariant() switch
		{
			"charging" => BatteryChargeState.Charging,
			"discharging" => BatteryChargeState.Discharging,
			"full" => BatteryChargeState.Full,
			"not charging" => BatteryChargeState.NotCharging,
			_ => BatteryChargeState.Unknown
		};
	}

	// Battery ids are readable by every plugin, so the Kindle serial is only published as a keyed hash.
	private string BatteryId(string kindleId)
	{
		var hash = HMACSHA256.HashData(Encoding.UTF8.GetBytes(_batteryKey), Encoding.UTF8.GetBytes(kindleId));
		return "kindle-" + Convert.ToHexStringLower(hash.AsSpan(0, 8));
	}

	private async Task PublishBatteryAsync(BatteryDevice battery)
	{
		if (_batteryContext is not { } context)
		{
			return;
		}

		try
		{
			await context.PublishAsync(battery);
		}
		catch (Exception exception) when (exception is not OperationCanceledException)
		{
			_logger.Warning(exception, "Publishing the Kindle battery failed");
		}
	}

	public async Task InitializeAsync(IDeviceProviderContext context, CancellationToken cancellationToken = default)
	{
		_deviceContext = context;
		foreach (var device in _devices.Values)
		{
			if (device.Connection is not null)
			{
				await ApplyLayoutAsync(device, false, cancellationToken);
			}
		}
	}

	public Task ShutdownAsync(CancellationToken cancellationToken = default)
	{
		return Task.CompletedTask;
	}

	public IReadOnlyList<DeviceDescriptor> GetDevices()
	{
		return _devices.Values
			.Where(device => device.Connection is not null)
			.Select(device => Describe(device, null))
			.ToList();
	}

	public async Task OnSessionOpenedAsync(IDeviceSession session, CancellationToken cancellationToken = default)
	{
		var device = _devices.GetOrAdd(session.ProviderDeviceId, id => new KindleDevice(id));
		if (session.KeyImageFormat is null)
		{
			_logger.Warning("The host serves no key images for this session, the Kindle stays blank");
		}

		session.KeyImageChanged += (_, e) => device.Forward(session, e.Image);
		session.SurfaceChanged += (_, e) =>
		{
			device.ForwardSurface(session, e.Surface);
			device.NoteSurfaceFolder(e.Surface);
			FollowProfileGrid(device, e.Surface);
		};
		session.Closed += (_, _) => device.DetachSession(session);
		var connection = device.AttachSession(session);
		if (connection is not null)
		{
			await PaintAllAsync(device, session, connection, cancellationToken);
		}
	}

	// The profile is not locked to one size: when its root folder grid changes, the layout follows.
	// Sub-folders are left alone, since re-opening the session would navigate back to the root.
	private void FollowProfileGrid(KindleDevice device, DeviceSurface surface)
	{
		var rows = surface.Layout.Rows;
		var columns = surface.Layout.Columns;
		if (surface.Folder is not { IsRoot: true }
			|| rows is < 1 or > KindleProtocol.MaxGridSize
			|| columns is < 1 or > KindleProtocol.MaxGridSize
			|| (rows == device.Rows && columns == device.Columns))
		{
			return;
		}

		_ = ReconfigureAsync(device, rows, columns, device.Landscape);
	}

	public async Task SetOrientationAsync(KindleDevice device, bool landscape)
	{
		if (device.Landscape != landscape)
		{
			await ReconfigureAsync(device, device.Rows, device.Columns, landscape);
		}
	}

	public IReadOnlyList<KindleDevice> ConnectedDevices(string? originClientId)
	{
		var connected = _devices.Values.Where(device => device.Connection is not null).ToList();
		var originDevice = originClientId is null
			? null
			: _deck?.GetClients().FirstOrDefault(client => client.ClientId == originClientId)?.DeviceId;
		var origin = connected.Where(device => originDevice is not null && device.Session?.DeviceId == originDevice)
			.ToList();
		return origin.Count > 0 ? origin : connected;
	}

	// The host routes navigation to one device when it is given that device's own client id.
	private string? ClientIdOf(KindleDevice device)
	{
		return device.Session is { } session
			? _deck?.GetClients().FirstOrDefault(client => client.DeviceId == session.DeviceId)?.ClientId
			: null;
	}

	private async Task NavigateConfirmedAsync(KindleDevice device, Func<Task> navigate)
	{
		var confirmation = new TaskCompletionSource<string>(TaskCreationOptions.RunContinuationsAsynchronously);
		device.PendingNavigation = confirmation;
		await navigate();
		var reached = await Task.WhenAny(confirmation.Task, Task.Delay(TimeSpan.FromSeconds(2))) == confirmation.Task;
		device.PendingNavigation = null;
		if (!reached)
		{
			_navigationBroadcasts = true;
			_logger.Warning(
				"The host did not move the Kindle; it likely sent the navigation to every client. Swipes are off "
				+ "until the plugin restarts on a host that keeps a plugin's device origin");
		}
	}

	public async Task OnNavigateAsync(KindleConnection connection, KindleMessage message)
	{
		if (_navigationBroadcasts)
		{
			return;
		}

		if (_deck is not { } deck
			|| !_devices.TryGetValue(connection.Id, out var device)
			|| device.Session?.CurrentSurface is not { } surface
			|| ClientIdOf(device) is not { } clientId)
		{
			_logger.Debug("Kindle swipe ignored: no deck, session or client id yet");
			return;
		}

		try
		{
			if (message.Fingers >= 2)
			{
				if (surface.Profile is { } profile
					&& DeckGestures.ProfileTarget(deck.GetProfiles(), profile.Id, message.Direction!) is { } nextProfile)
				{
					device.FolderHistory.Clear();
					await NavigateConfirmedAsync(device, () => deck.ChangeProfileAsync(nextProfile, clientId, connection.Closing));
				}

				return;
			}

			if (surface.Folder is not { } folder
				|| DeckGestures.FolderTarget(deck.GetFolders(), folder.Id, message.Direction!, device.FolderHistory)
					is not { } target)
			{
				return;
			}

			if (message.Direction == "down")
			{
				device.FolderHistory.Add(folder.Id);
			}

			await NavigateConfirmedAsync(device, () => deck.ChangeFolderAsync(target, clientId, connection.Closing));
		}
		catch (Exception exception) when (exception is not OperationCanceledException)
		{
			_logger.Warning(exception, "Navigating the Kindle failed");
		}
	}

	private async Task ReconfigureAsync(KindleDevice device, int rows, int columns, bool landscape)
	{
		var token = device.Connection?.Closing ?? CancellationToken.None;
		await device.RegistrationGate.WaitAsync(token);
		try
		{
			device.Rows = rows;
			device.Columns = columns;
			device.Landscape = landscape;
			_logger.Information(
				"Kindle {Device} now {Rows}x{Columns} {Orientation}",
				KindleServer.Mask(device.Id),
				rows,
				columns,
				landscape ? "landscape" : "portrait");
			device.Connection?.EnqueueLine(device.LayoutMessage());
			await ApplyLayoutAsync(device, true, token);
		}
		catch (OperationCanceledException)
		{
		}
		finally
		{
			device.RegistrationGate.Release();
		}
	}

	// An open session keeps the grid and key size it opened with, so a change re-registers the device.
	private async Task ApplyLayoutAsync(KindleDevice device, bool reopen, CancellationToken cancellationToken)
	{
		var layoutReference = await RegisterLayoutAsync(device, cancellationToken);
		if (_deviceContext is null)
		{
			return;
		}

		try
		{
			if (reopen && device.Registered)
			{
				await _deviceContext.UnregisterDeviceAsync(device.Id, cancellationToken);
			}

			await _deviceContext.RegisterDeviceAsync(Describe(device, layoutReference), cancellationToken);
			device.Registered = true;
		}
		catch (Exception exception) when (exception is not OperationCanceledException)
		{
			_logger.Warning(exception, "Registering Kindle {Device} failed", KindleServer.Mask(device.Id));
		}
	}

	public async Task OnConnectedAsync(KindleConnection connection)
	{
		var device = _devices.GetOrAdd(connection.Id, id => new KindleDevice(id));
		var (previous, _) = device.AttachConnection(connection);
		if (previous is not null)
		{
			await previous.DisposeAsync();
		}

		// The Kindle remembers its orientation; a different one than the open session needs a reopen. So does
		// a session the host opened from its stored layout before this process registered the current one.
		var reopen = device.Landscape != connection.Landscape
			|| (!device.Registered && device.Session is not null);
		device.Landscape = connection.Landscape;
		connection.EnqueueLine(device.LayoutMessage());

		await device.RegistrationGate.WaitAsync(connection.Closing);
		try
		{
			await ApplyLayoutAsync(device, reopen, connection.Closing);
		}
		finally
		{
			device.RegistrationGate.Release();
		}

		if (!reopen && device.Session is { } session)
		{
			await PaintAllAsync(device, session, connection, connection.Closing);
		}
	}

	public async Task<IAsyncDisposable?> ShowPairingCodeAsync(string kindleName, string code)
	{
		if (_context is null)
		{
			return null;
		}

		try
		{
			// Only the desktop app and admin sessions see it: the code must not appear on other decks.
			var handle = await _context.NotificationService.ShowAsync(new MacroDeck.Sdk.Notifications.NotificationOptions
			{
				Title = Strings.Pairing.Title(),
				Message = Strings.Pairing.Message(code: code, name: kindleName),
				Popup = MacroDeck.Sdk.Notifications.NotificationPopup.Dialog,
				Duration = KindlePairing.CodeLifetime,
				Dismissible = true,
				Target = MacroDeck.Sdk.Notifications.NotificationTarget.AdminUi
			});
			return new NotificationCloser(handle);
		}
		catch (Exception exception) when (exception is not OperationCanceledException)
		{
			_logger.Warning(exception, "Showing the Kindle pairing code failed");
			return null;
		}
	}

	private sealed class NotificationCloser(MacroDeck.Sdk.Notifications.INotificationHandle handle) : IAsyncDisposable
	{
		public async ValueTask DisposeAsync()
		{
			try
			{
				await handle.DismissAsync();
			}
			catch (Exception exception) when (exception is not OperationCanceledException)
			{
				// Already closed by the user or expired; nothing left to do.
			}
		}
	}

	public async Task OnRotateAsync(KindleConnection connection)
	{
		if (_devices.TryGetValue(connection.Id, out var device))
		{
			await SetOrientationAsync(device, !device.Landscape);
		}
	}

	public async Task OnDisconnectedAsync(KindleConnection connection)
	{
		if (!_devices.TryGetValue(connection.Id, out var device) || !device.DetachConnection(connection))
		{
			return;
		}

		if (device.Battery is { } battery)
		{
			// Out of reach, not gone: the battery stays listed with its last level.
			device.Battery = battery with { IsConnected = false, ChargeState = BatteryChargeState.Unknown };
			await PublishBatteryAsync(device.Battery);
		}

		if (_deviceContext is not null)
		{
			try
			{
				await _deviceContext.SetDevicePresenceAsync(connection.Id, DevicePresence.Offline);
			}
			catch (Exception exception)
			{
				_logger.Warning(exception, "Reporting a Kindle offline failed");
			}
		}
	}

	public async Task OnInputAsync(KindleConnection connection, KindleMessage message)
	{
		if (!_devices.TryGetValue(connection.Id, out var device)
			|| device.Session is not { } session
			|| !KindleProtocol.IsCell(message.Row, message.Column, device.Rows, device.Columns))
		{
			return;
		}

		var cell = (message.Row, message.Column);
		DeviceInteraction interaction;
		if (message.Type == "press")
		{
			var surface = session.CurrentSurface;
			var widget = KindleDevice.WidgetAt(surface, message.Row, message.Column);
			if (widget is null || !widget.SupportedInteractions.Contains(DeviceInteractionKind.Press))
			{
				return;
			}

			device.RememberPress(cell, widget.Id);
			interaction = new DeviceInteraction
			{
				Kind = DeviceInteractionKind.Press,
				Target = new DeviceInteractionTarget { WidgetId = widget.Id },
				SurfaceRevision = surface.Revision
			};
		}
		else
		{
			// The release belongs to the widget that was pressed, even when the press rebuilt the surface.
			if (device.TakePress(cell) is not { } widgetId)
			{
				return;
			}

			interaction = new DeviceInteraction
			{
				Kind = DeviceInteractionKind.Release,
				Target = new DeviceInteractionTarget { WidgetId = widgetId }
			};
		}

		try
		{
			var result = await session.SendInteractionAsync(interaction, connection.Closing);
			if (!result.IsAccepted)
			{
				_logger.Debug("Kindle {Kind} rejected: {Reason}", interaction.Kind, result.ReasonCode);
			}
		}
		catch (Exception exception) when (exception is not OperationCanceledException)
		{
			_logger.Warning(exception, "Sending a Kindle {Kind} failed", interaction.Kind);
		}
	}

	private static DeviceDescriptor Describe(KindleDevice device, string? layoutReference)
	{
		var connection = device.Connection;
		return new DeviceDescriptor(
			device.Id,
			connection?.Name ?? "Kindle",
			connection?.Model ?? "Kindle",
			"Amazon",
			layoutReference,
			new DeviceCapabilities
			{
				KeyCount = device.Rows * device.Columns,
				DisplayCount = 1,
				SupportsImages = true,
				SupportsText = true
			});
	}

	private async Task PaintAllAsync(
		KindleDevice device,
		IDeviceSession session,
		KindleConnection connection,
		CancellationToken token)
	{
		connection.ResetKeys();
		connection.EnqueueLine(KindleProtocol.Idle());
		connection.EnqueueLine(device.LayoutMessage());
		connection.EnqueueLine(device.SurfaceMessage(session.CurrentSurface));
		for (var row = 0; row < device.Rows; row++)
		{
			for (var column = 0; column < device.Columns; column++)
			{
				try
				{
					if (await session.GetKeyImageAsync(row, column, token) is { } image)
					{
						connection.EnqueueKey(image.Row, image.Column, image.Revision, image.Content);
					}
				}
				catch (Exception exception) when (exception is not OperationCanceledException)
				{
					_logger.Debug("Fetching key {Row},{Column} failed: {Reason}", row, column, exception.Message);
				}
			}
		}
	}
}
