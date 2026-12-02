using System.Net.NetworkInformation;
using System.Net.Sockets;
using System.Security.Cryptography;
using MacroDeck.Sdk.ConfigFlow;

namespace KindleBridge;

// Generates the pairing token on the host so it never has to be typed on an e-ink keyboard.
public sealed class KindleSetupFlow : IConfigFlow
{
	public const string TokenKey = "pairing_token";
	private const string StepId = "pair";

	private readonly string _token = Convert.ToHexStringLower(RandomNumberGenerator.GetBytes(16));

	public Task<ConfigFlowResult> StartAsync(IConfigFlowContext context, CancellationToken cancellationToken)
	{
		return Task.FromResult(ConfigFlowResult.Step(PairStep()));
	}

	public Task<ConfigFlowResult> SubmitAsync(
		string stepId,
		IReadOnlyDictionary<string, object?> input,
		IConfigFlowContext context,
		CancellationToken cancellationToken)
	{
		var values = new Dictionary<string, ConfigFlowValue>(StringComparer.Ordinal)
		{
			[TokenKey] = ConfigFlowValue.Secret(_token)
		};
		return Task.FromResult(ConfigFlowResult.Complete("Kindle Bridge", values));
	}

	private ConfigFlowStep PairStep()
	{
		var values = new List<ConfigFlowCopyValue>
		{
			new() { Label = Strings.Setup.Token(), Value = _token }
		};
		values.AddRange(LocalAddresses()
			.Select(address => new ConfigFlowCopyValue
			{
				Label = Strings.Setup.Address(), Value = $"{address}:{PluginIntegration.Port}"
			}));

		return new ConfigFlowStep
		{
			StepId = StepId,
			Title = Strings.Setup.Title(),
			Description = Strings.Setup.Description(),
			Values = values,
			Fields = []
		};
	}

	private static IEnumerable<string> LocalAddresses()
	{
		return NetworkInterface.GetAllNetworkInterfaces()
			.Where(nic => nic.OperationalStatus == OperationalStatus.Up
				&& nic.NetworkInterfaceType != NetworkInterfaceType.Loopback)
			.SelectMany(nic => nic.GetIPProperties().UnicastAddresses)
			.Where(address => address.Address.AddressFamily == AddressFamily.InterNetwork)
			.Select(address => address.Address.ToString())
			.Distinct();
	}
}
