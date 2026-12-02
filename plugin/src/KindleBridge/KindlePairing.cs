using System.Security.Cryptography;
using System.Text;

namespace KindleBridge;

// Bluetooth-style pairing: the plugin shows a short code on the computer, the Kindle types it in and
// receives the long token. The code never travels to the Kindle, and guessing is bounded.
public sealed class KindlePairing
{
	public const int MaxAttemptsPerCode = 3;
	public const int MaxPairingsPerWindow = 5;
	public static readonly TimeSpan Window = TimeSpan.FromMinutes(1);
	public static readonly TimeSpan CodeLifetime = TimeSpan.FromMinutes(2);

	private readonly object _gate = new();
	private readonly Queue<DateTimeOffset> _recentStarts = new();
	private readonly Func<DateTimeOffset> _now;

	public KindlePairing(Func<DateTimeOffset>? now = null)
	{
		_now = now ?? (() => DateTimeOffset.UtcNow);
	}

	// Null when too many pairings were started recently; six guesses-per-minute caps brute force far below 1e6.
	public string? StartCode()
	{
		lock (_gate)
		{
			var now = _now();
			while (_recentStarts.Count > 0 && now - _recentStarts.Peek() > Window)
			{
				_recentStarts.Dequeue();
			}

			if (_recentStarts.Count >= MaxPairingsPerWindow)
			{
				return null;
			}

			_recentStarts.Enqueue(now);
			return RandomNumberGenerator.GetInt32(0, 1_000_000).ToString("D6", System.Globalization.CultureInfo.InvariantCulture);
		}
	}

	public static bool Matches(string expected, string? entered)
	{
		return entered is not null
			&& CryptographicOperations.FixedTimeEquals(Encoding.UTF8.GetBytes(expected), Encoding.UTF8.GetBytes(entered));
	}
}
