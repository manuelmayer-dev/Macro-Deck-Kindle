using System.Net;
using System.Net.Sockets;
using System.Security.Cryptography;
using System.Text;
using Serilog;

namespace KindleBridge;

public interface IKindleEvents
{
	Task OnConnectedAsync(KindleConnection connection);
	Task OnInputAsync(KindleConnection connection, KindleMessage message);
	Task OnBatteryAsync(KindleConnection connection, KindleMessage message);
	Task OnRotateAsync(KindleConnection connection);
	Task OnNavigateAsync(KindleConnection connection, KindleMessage message);
	Task OnDisconnectedAsync(KindleConnection connection);

	// Shows the pairing code on the computer; disposing the result closes it again.
	Task<IAsyncDisposable?> ShowPairingCodeAsync(string kindleName, string code);
}

public sealed class KindleServer : IAsyncDisposable
{
	private static readonly TimeSpan _helloTimeout = TimeSpan.FromSeconds(10);
	private static readonly TimeSpan _pingInterval = TimeSpan.FromSeconds(15);

	private readonly ILogger _logger;
	private readonly IKindleEvents _events;
	private readonly byte[] _token;
	private readonly string _tokenText;
	private readonly KindlePairing _pairing = new();
	private readonly CancellationTokenSource _stopping = new();
	private TcpListener? _listener;
	private Task? _acceptLoop;

	public KindleServer(ILogger logger, IKindleEvents events, string token)
	{
		_logger = logger.ForContext<KindleServer>();
		_events = events;
		_token = Encoding.UTF8.GetBytes(token);
		_tokenText = token;
	}

	public int LocalPort => ((IPEndPoint)_listener!.LocalEndpoint).Port;

	public void Start(int port)
	{
		_listener = new TcpListener(IPAddress.Any, port);
		_listener.Start();
		_logger.Information("Listening for Kindles on port {Port}", port);
		_acceptLoop = Task.Run(AcceptLoopAsync);
	}

	private async Task AcceptLoopAsync()
	{
		while (!_stopping.IsCancellationRequested)
		{
			TcpClient client;
			try
			{
				client = await _listener!.AcceptTcpClientAsync(_stopping.Token);
			}
			catch (Exception exception) when (exception is OperationCanceledException or ObjectDisposedException)
			{
				return;
			}
			catch (SocketException exception)
			{
				_logger.Warning(exception, "Accepting a Kindle connection failed");
				continue;
			}

			_ = Task.Run(() => ServeAsync(client));
		}
	}

	private async Task ServeAsync(TcpClient client)
	{
		client.NoDelay = true;
		var remote = client.Client.RemoteEndPoint?.ToString() ?? "unknown";
		var reader = new LineReader(client.GetStream());
		KindleConnection? connection = null;
		try
		{
			using var helloTimeout = CancellationTokenSource.CreateLinkedTokenSource(_stopping.Token);
			helloTimeout.CancelAfter(_helloTimeout);
			var hello = KindleProtocol.Parse(await reader.ReadLineAsync(helloTimeout.Token) ?? string.Empty);
			if (hello is { Type: "pair" })
			{
				await PairAsync(client, reader, hello, remote);
				return;
			}

			if (hello is not { Type: "hello", Id.Length: > 0 } || !IsTokenValid(hello.Token))
			{
				_logger.Warning("Refused a Kindle connection from {Remote}: bad hello or pairing token", remote);
				await WriteAndCloseAsync(client, KindleProtocol.Error("pairing token rejected"));
				return;
			}

			connection = new KindleConnection(client, hello.Id!, hello.Name ?? "Kindle", hello.Model ?? "Kindle")
			{
				Landscape = hello.Landscape
			};
			await connection.WriteImmediateAsync(KindleProtocol.Welcome(), _stopping.Token);
			connection.Start();
			_logger.Information("Kindle {Device} connected from {Remote}", Mask(connection.Id), remote);
			await _events.OnConnectedAsync(connection);

			using var closing = CancellationTokenSource.CreateLinkedTokenSource(_stopping.Token, connection.Closing);
			using var pinger = new PeriodicTimer(_pingInterval);
			var pings = PingAsync(connection, pinger, closing.Token);
			while (await reader.ReadLineAsync(closing.Token) is { } line)
			{
				var message = KindleProtocol.Parse(line);
				if (message is { Type: "press" or "release" })
				{
					await _events.OnInputAsync(connection, message);
				}
				else if (message is { Type: "battery", Level: >= 0 and <= 100 })
				{
					await _events.OnBatteryAsync(connection, message);
				}
				else if (message is { Type: "rotate" })
				{
					await _events.OnRotateAsync(connection);
				}
				else if (message is { Type: "navigate", Direction: "left" or "right" or "up" or "down" })
				{
					await _events.OnNavigateAsync(connection, message);
				}
				else if (message is { Type: "frontlightResult" })
				{
					connection.CompleteRequest(message);
				}
			}

			await closing.CancelAsync();
			await pings;
		}
		catch (Exception exception) when (exception is IOException or OperationCanceledException
			or ObjectDisposedException or SocketException or InvalidDataException)
		{
			_logger.Debug("Kindle connection from {Remote} ended: {Reason}", remote, exception.Message);
		}
		finally
		{
			if (connection is not null)
			{
				_logger.Information("Kindle {Device} disconnected", Mask(connection.Id));
				await _events.OnDisconnectedAsync(connection);
				await connection.DisposeAsync();
			}
			else
			{
				client.Dispose();
			}
		}
	}

	private static async Task PingAsync(KindleConnection connection, PeriodicTimer timer, CancellationToken token)
	{
		try
		{
			while (await timer.WaitForNextTickAsync(token))
			{
				connection.EnqueueLine(KindleProtocol.Ping());
			}
		}
		catch (OperationCanceledException)
		{
		}
	}

	private async Task PairAsync(TcpClient client, LineReader reader, KindleMessage request, string remote)
	{
		var stream = client.GetStream();
		async Task SendAsync(object message)
		{
			await stream.WriteAsync(Encoding.UTF8.GetBytes(System.Text.Json.JsonSerializer.Serialize(message) + "\n"));
		}

		if (_pairing.StartCode() is not { } code)
		{
			_logger.Warning("Refused a Kindle pairing from {Remote}: too many pairings in the last minute", remote);
			await SendAsync(new { type = "pairFailed", reason = "busy" });
			return;
		}

		var name = string.IsNullOrWhiteSpace(request.Name) ? "Kindle" : request.Name.Trim();
		_logger.Information("Kindle at {Remote} asked to pair; the code is shown in Macro Deck", remote);
		await using var shown = await _events.ShowPairingCodeAsync(name, code);
		await SendAsync(new { type = "pairing" });

		using var lifetime = CancellationTokenSource.CreateLinkedTokenSource(_stopping.Token);
		lifetime.CancelAfter(KindlePairing.CodeLifetime);
		for (var attempt = 1; attempt <= KindlePairing.MaxAttemptsPerCode; attempt++)
		{
			var answer = KindleProtocol.Parse(await reader.ReadLineAsync(lifetime.Token) ?? string.Empty);
			if (answer is not { Type: "pairCode" })
			{
				return;
			}

			if (KindlePairing.Matches(code, answer.Code))
			{
				_logger.Information("Kindle at {Remote} paired", remote);
				await SendAsync(new { type = "paired", token = _tokenText });
				return;
			}

			await SendAsync(new { type = "pairFailed", reason = "code", attemptsLeft = KindlePairing.MaxAttemptsPerCode - attempt });
		}

		_logger.Warning("Kindle pairing from {Remote} failed: wrong code too often", remote);
	}

	private bool IsTokenValid(string? token)
	{
		return token is not null && CryptographicOperations.FixedTimeEquals(Encoding.UTF8.GetBytes(token), _token);
	}

	private static async Task WriteAndCloseAsync(TcpClient client, string line)
	{
		try
		{
			await client.GetStream().WriteAsync(Encoding.UTF8.GetBytes(line + "\n"));
		}
		finally
		{
			client.Dispose();
		}
	}

	public static string Mask(string id)
	{
		return id.Length <= 4 ? "****" : string.Concat(id.AsSpan(0, 4), new string('*', id.Length - 4));
	}

	public async ValueTask DisposeAsync()
	{
		await _stopping.CancelAsync();
		_listener?.Stop();
		if (_acceptLoop is not null)
		{
			await _acceptLoop;
		}

		_stopping.Dispose();
	}

	// Bounded line reader: a peer that never sends a newline cannot grow memory without limit.
	private sealed class LineReader(Stream stream)
	{
		private readonly byte[] _buffer = new byte[KindleProtocol.MaxLineLength];
		private int _start;
		private int _end;

		public async Task<string?> ReadLineAsync(CancellationToken cancellationToken)
		{
			while (true)
			{
				var newline = Array.IndexOf(_buffer, (byte)'\n', _start, _end - _start);
				if (newline >= 0)
				{
					var line = Encoding.UTF8.GetString(_buffer, _start, newline - _start).TrimEnd('\r');
					_start = newline + 1;
					return line;
				}

				if (_start > 0)
				{
					Buffer.BlockCopy(_buffer, _start, _buffer, 0, _end - _start);
					_end -= _start;
					_start = 0;
				}

				if (_end == _buffer.Length)
				{
					throw new InvalidDataException("line too long");
				}

				var read = await stream.ReadAsync(_buffer.AsMemory(_end), cancellationToken);
				if (read == 0)
				{
					return null;
				}

				_end += read;
			}
		}
	}
}
