using System.Text.Json;

namespace KindleBridge;

public sealed record KindleMessage
{
	public string Type { get; init; } = string.Empty;
	public string? Token { get; init; }
	public string? Id { get; init; }
	public string? Name { get; init; }
	public string? Model { get; init; }
	public int Row { get; init; }
	public int Column { get; init; }
	public int? Level { get; init; }
	public string? State { get; init; }
	public bool Landscape { get; init; }
	public string? RequestId { get; init; }
	public bool Ok { get; init; }
	public string? Direction { get; init; }
	public string? Code { get; init; }
	public int Fingers { get; init; }
}

// Newline-delimited JSON in both directions, so the Kindle client needs nothing beyond the Go standard library.
public static class KindleProtocol
{
	public const int DefaultRows = 4;
	public const int DefaultColumns = 3;
	public const int MaxGridSize = 8;
	public const int PanelShortSide = 600;
	public const int PanelLongSide = 800;
	// 40 px of the panel stay free for the client's status bar, in either orientation.
	public const int StatusBarHeight = 40;
	public const int MaxLineLength = 4096;

	private static readonly JsonSerializerOptions _json = new(JsonSerializerDefaults.Web);

	public static KindleMessage? Parse(string line)
	{
		try
		{
			return JsonSerializer.Deserialize<KindleMessage>(line, _json);
		}
		catch (JsonException)
		{
			return null;
		}
	}

	public static bool IsCell(int row, int column, int rows, int columns)
	{
		return row >= 0 && row < rows && column >= 0 && column < columns;
	}

	// The canvas the keys share: the panel turned to the orientation, minus the status bar.
	public static (int Width, int Height) KeyArea(bool landscape)
	{
		return landscape
			? (PanelLongSide, PanelShortSide - StatusBarHeight)
			: (PanelShortSide, PanelLongSide - StatusBarHeight);
	}

	// Keys stay square like in the other clients; the grid is centred in whatever space is left.
	public static (int Width, int Height) KeySize(int rows, int columns, bool landscape)
	{
		var (width, height) = KeyArea(landscape);
		var side = Math.Min(width / columns, height / rows);
		return (side, side);
	}

	public static string Welcome()
	{
		return Serialize(new { type = "welcome" });
	}

	public static string Layout(int rows, int columns, bool landscape)
	{
		return Serialize(new { type = "layout", rows, columns, statusBarHeight = StatusBarHeight, landscape });
	}

	public static string Error(string message)
	{
		return Serialize(new { type = "error", message });
	}

	public static string Ping()
	{
		return Serialize(new { type = "ping" });
	}

	public static string Idle()
	{
		return Serialize(new { type = "idle" });
	}

	public static string Widgets(string title, IEnumerable<(int Row, int Column, int Rows, int Columns)> widgets)
	{
		var list = widgets
			.Select(widget => new { row = widget.Row, column = widget.Column, rows = widget.Rows, columns = widget.Columns })
			.ToList();
		return Serialize(new { type = "widgets", title, widgets = list });
	}

	public static string Frontlight(string requestId, string mode, int level)
	{
		return Serialize(new { type = "frontlight", requestId, mode, level });
	}

	public static string Key(int row, int column, long revision, ReadOnlySpan<byte> png)
	{
		return Serialize(new { type = "key", row, column, revision, png = Convert.ToBase64String(png) });
	}

	private static string Serialize<T>(T value)
	{
		return JsonSerializer.Serialize(value, _json);
	}
}
