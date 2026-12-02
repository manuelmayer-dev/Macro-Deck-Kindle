using MacroDeck.Sdk.Batteries;
using MacroDeck.Sdk.Devices;

namespace KindleBridge;

// Joins the two independent lifetimes of a Kindle: its TCP connection and its host session.
public sealed class KindleDevice(string id)
{
	private readonly object _gate = new();
	private readonly Dictionary<(int Row, int Column), string> _pressed = [];

	public string Id { get; } = id;
	public SemaphoreSlim RegistrationGate { get; } = new(1, 1);
	public KindleConnection? Connection { get; private set; }
	public IDeviceSession? Session { get; private set; }
	public BatteryDevice? Battery { get; set; }

	// The grid and orientation the device's layout was last registered with; the host renders exactly that.
	public int Rows { get; set; } = KindleProtocol.DefaultRows;
	public int Columns { get; set; } = KindleProtocol.DefaultColumns;
	public bool Landscape { get; set; }
	public bool Registered { get; set; }

	// Folders left by swiping down, so swiping up returns into the one the reader came from.
	public List<string> FolderHistory { get; } = [];

	// Completed by the next surface whose folder differs, to confirm a navigation reached this device.
	public TaskCompletionSource<string>? PendingNavigation { get; set; }

	public void NoteSurfaceFolder(DeviceSurface surface)
	{
		if (surface.Folder?.Id is { } folderId)
		{
			PendingNavigation?.TrySetResult(folderId);
		}
	}

	public string LayoutMessage()
	{
		return KindleProtocol.Layout(Rows, Columns, Landscape);
	}

	public (KindleConnection? Previous, IDeviceSession? Session) AttachConnection(KindleConnection connection)
	{
		lock (_gate)
		{
			var previous = Connection;
			Connection = connection;
			_pressed.Clear();
			return (previous, Session);
		}
	}

	public bool DetachConnection(KindleConnection connection)
	{
		lock (_gate)
		{
			if (!ReferenceEquals(Connection, connection))
			{
				return false;
			}

			Connection = null;
			_pressed.Clear();
			return true;
		}
	}

	public KindleConnection? AttachSession(IDeviceSession session)
	{
		lock (_gate)
		{
			Session = session;
			_pressed.Clear();
			return Connection;
		}
	}

	public void DetachSession(IDeviceSession session)
	{
		KindleConnection? connection;
		lock (_gate)
		{
			if (!ReferenceEquals(Session, session))
			{
				return;
			}

			Session = null;
			connection = Connection;
		}

		connection?.ResetKeys();
		connection?.EnqueueLine(KindleProtocol.Idle());
	}

	public void Forward(IDeviceSession session, DeviceKeyImage image)
	{
		KindleConnection? connection;
		lock (_gate)
		{
			if (!ReferenceEquals(Session, session))
			{
				return;
			}

			connection = Connection;
		}

		connection?.EnqueueKey(image.Row, image.Column, image.Revision, image.Content);
	}

	public void ForwardSurface(IDeviceSession session, DeviceSurface surface)
	{
		KindleConnection? connection;
		lock (_gate)
		{
			if (!ReferenceEquals(Session, session))
			{
				return;
			}

			connection = Connection;
		}

		connection?.EnqueueLine(SurfaceMessage(surface));
	}

	public string SurfaceMessage(DeviceSurface surface)
	{
		var title = surface.Folder?.Name ?? surface.Profile?.Name ?? string.Empty;
		return KindleProtocol.Widgets(title, WidgetCells(surface, Rows, Columns));
	}

	public static IEnumerable<(int Row, int Column, int Rows, int Columns)> WidgetCells(
		DeviceSurface surface,
		int gridRows,
		int gridColumns)
	{
		foreach (var widget in surface.Widgets)
		{
			var row = widget.PositionY;
			var column = widget.PositionX;
			if (!KindleProtocol.IsCell(row, column, gridRows, gridColumns))
			{
				continue;
			}

			var rows = Math.Min(Math.Max(1, widget.Height), gridRows - row);
			var columns = Math.Min(Math.Max(1, widget.Width), gridColumns - column);
			yield return (row, column, rows, columns);
		}
	}

	public void RememberPress((int Row, int Column) cell, string widgetId)
	{
		lock (_gate)
		{
			_pressed[cell] = widgetId;
		}
	}

	public string? TakePress((int Row, int Column) cell)
	{
		lock (_gate)
		{
			return _pressed.Remove(cell, out var widgetId) ? widgetId : null;
		}
	}

	public static DeviceSurfaceWidget? WidgetAt(DeviceSurface surface, int row, int column)
	{
		return surface.Widgets.FirstOrDefault(widget => column >= widget.PositionX
			&& column < widget.PositionX + Math.Max(1, widget.Width)
			&& row >= widget.PositionY
			&& row < widget.PositionY + Math.Max(1, widget.Height));
	}
}
