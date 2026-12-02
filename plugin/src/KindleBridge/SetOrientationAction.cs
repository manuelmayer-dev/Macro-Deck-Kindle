using MacroDeck.Localization;
using MacroDeck.Sdk.Actions;

namespace KindleBridge;

public sealed class SetOrientationAction(PluginIntegration integration) : IActionDefinition
{
	public const string ToggleValue = "toggle";
	public const string PortraitValue = "portrait";
	public const string LandscapeValue = "landscape";

	public string Id => "set-orientation";

	public LocalizedText Name => Strings.Actions.SetOrientation.Name();

	public LocalizedText Description => Strings.Actions.SetOrientation.Description();

	public IReadOnlyList<ActionParameter> Parameters { get; } =
	[
		ActionParameter.Choice(
			"orientation",
			[
				new ActionParameterOption { Value = ToggleValue, Label = Strings.Actions.SetOrientation.Toggle() },
				new ActionParameterOption { Value = PortraitValue, Label = Strings.Actions.SetOrientation.Portrait() },
				new ActionParameterOption { Value = LandscapeValue, Label = Strings.Actions.SetOrientation.Landscape() }
			],
			label: Strings.Actions.SetOrientation.Label(),
			defaultValue: ToggleValue,
			required: true)
	];

	public IActionExecutor CreateExecutor()
	{
		return new Executor(integration);
	}

	private sealed class Executor(PluginIntegration integration) : IActionExecutor
	{
		public async Task<ActionResult> ExecuteAsync(ActionExecutionContext context)
		{
			var choice = context.Parameters.GetValueOrDefault("orientation") as string ?? ToggleValue;
			if (choice is not (ToggleValue or PortraitValue or LandscapeValue))
			{
				return ActionResult.Failed(
					ActionErrorCodes.InvalidParameter,
					Strings.Actions.SetOrientation.InvalidChoice());
			}

			// A press on a Kindle turns that Kindle; from anywhere else every connected Kindle turns.
			var devices = integration.ConnectedDevices(context.OriginClientId);
			if (devices.Count == 0)
			{
				return ActionResult.Failed(ActionErrorCodes.NotConnected, Strings.Actions.SetOrientation.NoKindle());
			}

			foreach (var device in devices)
			{
				var landscape = choice switch
				{
					PortraitValue => false,
					LandscapeValue => true,
					_ => !device.Landscape
				};
				await integration.SetOrientationAsync(device, landscape);
			}

			return ActionResult.Success();
		}
	}
}
