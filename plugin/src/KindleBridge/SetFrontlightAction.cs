using MacroDeck.Localization;
using MacroDeck.Sdk.Actions;

namespace KindleBridge;

public sealed class SetFrontlightAction(PluginIntegration integration) : IActionDefinition
{
	private static readonly TimeSpan _answerTimeout = TimeSpan.FromSeconds(3);
	private static readonly string[] _modes = ["set", "up", "down", "on", "off", "toggle"];

	public string Id => "set-frontlight";

	public LocalizedText Name => Strings.Actions.SetFrontlight.Name();

	public LocalizedText Description => Strings.Actions.SetFrontlight.Description();

	public IReadOnlyList<ActionParameter> Parameters { get; } =
	[
		ActionParameter.Choice(
			"mode",
			[
				new ActionParameterOption { Value = "set", Label = Strings.Actions.SetFrontlight.ModeSet() },
				new ActionParameterOption { Value = "up", Label = Strings.Actions.SetFrontlight.ModeUp() },
				new ActionParameterOption { Value = "down", Label = Strings.Actions.SetFrontlight.ModeDown() },
				new ActionParameterOption { Value = "on", Label = Strings.Actions.SetFrontlight.ModeOn() },
				new ActionParameterOption { Value = "off", Label = Strings.Actions.SetFrontlight.ModeOff() },
				new ActionParameterOption { Value = "toggle", Label = Strings.Actions.SetFrontlight.ModeToggle() }
			],
			label: Strings.Actions.SetFrontlight.Mode(),
			defaultValue: "set",
			required: true),
		ActionParameter.Slider(
			"level",
			0,
			100,
			label: Strings.Actions.SetFrontlight.Level(),
			description: Strings.Actions.SetFrontlight.LevelDescription(),
			step: 5,
			defaultValue: 50)
	];

	public IActionExecutor CreateExecutor()
	{
		return new Executor(integration);
	}

	private sealed class Executor(PluginIntegration integration) : IActionExecutor
	{
		public async Task<ActionResult> ExecuteAsync(ActionExecutionContext context)
		{
			var mode = context.Parameters.GetValueOrDefault("mode") as string ?? "set";
			if (!_modes.Contains(mode))
			{
				return ActionResult.Failed(
					ActionErrorCodes.InvalidParameter,
					Strings.Actions.SetFrontlight.InvalidMode());
			}

			var level = Math.Clamp(
				(int)Math.Round(Convert.ToDouble(
					context.Parameters.GetValueOrDefault("level") ?? 50,
					System.Globalization.CultureInfo.InvariantCulture)),
				0,
				100);

			var devices = integration.ConnectedDevices(context.OriginClientId);
			if (devices.Count == 0)
			{
				return ActionResult.Failed(ActionErrorCodes.NotConnected, Strings.Actions.SetOrientation.NoKindle());
			}

			foreach (var device in devices)
			{
				if (device.Connection is not { } connection)
				{
					return ActionResult.Failed(ActionErrorCodes.NotConnected, Strings.Actions.SetOrientation.NoKindle());
				}

				var answer = await connection.RequestAsync(
					requestId => KindleProtocol.Frontlight(requestId, mode, level),
					_answerTimeout,
					context.CancellationToken);
				if (answer is null)
				{
					return ActionResult.Failed(ActionErrorCodes.Timeout, Strings.Actions.SetFrontlight.NoAnswer());
				}

				if (!answer.Ok)
				{
					return ActionResult.Failed(ActionErrorCodes.Unavailable, Strings.Actions.SetFrontlight.Unsupported());
				}
			}

			return ActionResult.Success();
		}
	}
}
