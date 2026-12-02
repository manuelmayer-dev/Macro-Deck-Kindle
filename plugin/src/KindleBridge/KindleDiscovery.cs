using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Text.Json;
using Serilog;

namespace KindleBridge;

// Answers a Kindle's UDP broadcast so it can list this computer without anyone typing an IP address.
// Only name and port are revealed; pairing still needs the code shown on this computer.
public sealed class KindleDiscovery : IAsyncDisposable
{
	public const int Port = 8198;
	private const int MaxDatagram = 512;

	private readonly ILogger _logger;
	private readonly int _bridgePort;
	private readonly CancellationTokenSource _stopping = new();
	private UdpClient? _udp;
	private Task? _loop;

	public KindleDiscovery(ILogger logger, int bridgePort)
	{
		_logger = logger.ForContext<KindleDiscovery>();
		_bridgePort = bridgePort;
	}

	public void Start(int port = Port)
	{
		try
		{
			_udp = new UdpClient(new IPEndPoint(IPAddress.Any, port));
			_loop = Task.Run(LoopAsync);
		}
		catch (SocketException exception)
		{
			_logger.Warning(exception, "Kindle discovery unavailable on UDP {Port}; Kindles can still use a saved address", port);
		}
	}

	public bool IsStarted => _loop is not null;

	public int LocalPort => ((IPEndPoint)_udp!.Client.LocalEndPoint!).Port;

	public static byte[] Answer(byte[] request, string name, int bridgePort)
	{
		if (request.Length > MaxDatagram)
		{
			return [];
		}

		try
		{
			using var json = JsonDocument.Parse(request);
			if (!json.RootElement.TryGetProperty("type", out var type) || type.GetString() != "discover")
			{
				return [];
			}
		}
		catch (JsonException)
		{
			return [];
		}

		return Encoding.UTF8.GetBytes(JsonSerializer.Serialize(new { type = "bridge", name, port = bridgePort }));
	}

	private async Task LoopAsync()
	{
		while (!_stopping.IsCancellationRequested)
		{
			try
			{
				var received = await _udp!.ReceiveAsync(_stopping.Token);
				var answer = Answer(received.Buffer, Environment.MachineName, _bridgePort);
				if (answer.Length > 0)
				{
					await _udp.SendAsync(answer, received.RemoteEndPoint, _stopping.Token);
				}
			}
			catch (Exception exception) when (exception is OperationCanceledException or ObjectDisposedException)
			{
				return;
			}
			catch (SocketException exception)
			{
				_logger.Debug("Kindle discovery datagram failed: {Reason}", exception.Message);
			}
		}
	}

	public async ValueTask DisposeAsync()
	{
		await _stopping.CancelAsync();
		_udp?.Dispose();
		if (_loop is not null)
		{
			await _loop;
		}

		_stopping.Dispose();
	}
}
