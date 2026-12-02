using System.Collections.Concurrent;
using System.Net.Sockets;
using System.Security.Cryptography;
using System.Text;
using System.Threading.Channels;

namespace KindleBridge;

// One connected Kindle. A single writer owns the socket; a newer picture for a cell replaces one not sent yet.
public sealed class KindleConnection : IAsyncDisposable
{
	private readonly TcpClient _client;
	private readonly NetworkStream _stream;
	private readonly object _gate = new();
	private readonly Dictionary<(int Row, int Column), PendingKey> _pendingKeys = [];
	private readonly Dictionary<(int Row, int Column), long> _lastRevisions = [];
	private readonly Dictionary<(int Row, int Column), byte[]> _shownHashes = [];
	private readonly Queue<string> _pendingLines = new();
	private readonly Channel<bool> _wake = Channel.CreateBounded<bool>(
		new BoundedChannelOptions(1) { FullMode = BoundedChannelFullMode.DropWrite });
	private readonly CancellationTokenSource _closing = new();
	private readonly ConcurrentDictionary<string, TaskCompletionSource<KindleMessage>> _requests =
		new(StringComparer.Ordinal);
	private Task? _writer;

	public KindleConnection(TcpClient client, string id, string name, string model)
	{
		_client = client;
		_stream = client.GetStream();
		Id = id;
		Name = name;
		Model = model;
	}

	public string Id { get; }
	public string Name { get; }
	public string Model { get; }
	// The orientation the Kindle last ran in, remembered on the device across restarts.
	public bool Landscape { get; init; }
	public CancellationToken Closing => _closing.Token;

	public void Start()
	{
		_writer = Task.Run(WriteLoopAsync);
	}

	// Sends a request the Kindle answers with the same requestId; null when it does not answer in time.
	public async Task<KindleMessage?> RequestAsync(
		Func<string, string> line,
		TimeSpan timeout,
		CancellationToken cancellationToken)
	{
		var requestId = Guid.NewGuid().ToString("N");
		var answer = new TaskCompletionSource<KindleMessage>(TaskCreationOptions.RunContinuationsAsynchronously);
		_requests[requestId] = answer;
		try
		{
			EnqueueLine(line(requestId));
			using var timer = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken, Closing);
			timer.CancelAfter(timeout);
			return await answer.Task.WaitAsync(timer.Token);
		}
		catch (OperationCanceledException) when (!cancellationToken.IsCancellationRequested)
		{
			return null;
		}
		finally
		{
			_requests.TryRemove(requestId, out _);
		}
	}

	public void CompleteRequest(KindleMessage answer)
	{
		if (answer.RequestId is { } requestId && _requests.TryRemove(requestId, out var pending))
		{
			pending.TrySetResult(answer);
		}
	}

	public void ResetKeys()
	{
		lock (_gate)
		{
			_pendingKeys.Clear();
			_lastRevisions.Clear();
			_shownHashes.Clear();
		}
	}

	public void EnqueueKey(int row, int column, long revision, ReadOnlyMemory<byte> png)
	{
		var cell = (row, column);
		lock (_gate)
		{
			if (_lastRevisions.TryGetValue(cell, out var last) && revision <= last)
			{
				return;
			}

			_lastRevisions[cell] = revision;
			_pendingKeys[cell] = new PendingKey(revision, png.ToArray());
		}

		_wake.Writer.TryWrite(true);
	}

	public void EnqueueLine(string line)
	{
		lock (_gate)
		{
			_pendingLines.Enqueue(line);
		}

		_wake.Writer.TryWrite(true);
	}

	public async Task WriteImmediateAsync(string line, CancellationToken cancellationToken)
	{
		var bytes = Encoding.UTF8.GetBytes(line + "\n");
		await _stream.WriteAsync(bytes, cancellationToken);
		await _stream.FlushAsync(cancellationToken);
	}

	private async Task WriteLoopAsync()
	{
		try
		{
			while (await _wake.Reader.WaitToReadAsync(_closing.Token))
			{
				_wake.Reader.TryRead(out _);
				foreach (var line in TakeBatch())
				{
					await WriteImmediateAsync(line, _closing.Token);
				}
			}
		}
		catch (Exception exception) when (exception is OperationCanceledException or IOException or ObjectDisposedException)
		{
			await _closing.CancelAsync();
		}
	}

	private List<string> TakeBatch()
	{
		var lines = new List<string>();
		lock (_gate)
		{
			while (_pendingLines.Count > 0)
			{
				lines.Add(_pendingLines.Dequeue());
			}

			foreach (var (cell, key) in _pendingKeys)
			{
				var hash = SHA256.HashData(key.Png);
				if (_shownHashes.TryGetValue(cell, out var shown) && shown.AsSpan().SequenceEqual(hash))
				{
					continue;
				}

				_shownHashes[cell] = hash;
				lines.Add(KindleProtocol.Key(cell.Row, cell.Column, key.Revision, key.Png));
			}

			_pendingKeys.Clear();
		}

		return lines;
	}

	public async ValueTask DisposeAsync()
	{
		await _closing.CancelAsync();
		_wake.Writer.TryComplete();
		_client.Dispose();
		if (_writer is not null)
		{
			await _writer.ConfigureAwait(false);
		}

		_closing.Dispose();
	}

	private sealed record PendingKey(long Revision, byte[] Png);
}
