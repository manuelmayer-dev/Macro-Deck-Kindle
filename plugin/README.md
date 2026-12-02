# Kindle Bridge

The Macro Deck 3 plugin side of [Macro Deck for Kindle](../README.md). It registers each connected
Kindle as a Macro Deck device, has the host render that device's keys as greyscale PNG images, and
sends them to the Kindle client over the local network. Taps come back as press and release
interactions, so Macro Deck handles short presses, long presses and double taps itself.

> [!WARNING]
> A demo of what Macro Deck 3 devices can do, not a finished product. Read the disclaimer in the
> [main README](../README.md#disclaimer) before you use it.

## What the plugin provides

| Part | Description |
| --- | --- |
| Integration | One-step setup that creates the pairing secret and starts the bridge. |
| Device provider | One device per Kindle, with a layout that follows the profile's grid in portrait and landscape. |
| Battery provider | Publishes each Kindle's battery level and charging state. |
| Action: Set orientation | Switches a Kindle between portrait and landscape, or toggles it. |
| Action: Set front light | Sets, raises, lowers or toggles a Kindle's front light. |

The bridge listens on TCP 8197 for Kindle clients and answers discovery requests on UDP 8198. A
Kindle pairs by sending a request; Macro Deck shows a six-digit code that the user types on the
Kindle, and only then does the Kindle receive the secret it uses to connect.

## Requirements

- Macro Deck 3.1.0-beta.5 or newer, which brings host-rendered key images for devices.
- To build: the .NET 10 SDK and the `macrodeck-plugin` CLI in the same version as the SDK packages
  (see `Directory.Packages.props`).

## Develop

Run the plugin against a running Macro Deck with developer mode on, and approve the pairing prompt:

```bash
macrodeck-plugin run --project src/KindleBridge --host-url http://127.0.0.1:8193 --state-directory ../.dev-state
```

Run the tests and the conformance suite:

```bash
dotnet test
```

```bash
macrodeck-plugin test --project src/KindleBridge
```

Build the installable package for every platform in the manifest:

```bash
macrodeck-plugin build --source src/KindleBridge --output ../dist
```

## Project layout

| Path | Contents |
| --- | --- |
| `src/KindleBridge/PluginIntegration.cs` | Integration, device and layout registration, battery, actions. |
| `src/KindleBridge/KindleServer.cs` | TCP server, hello and pairing handshake, message routing. |
| `src/KindleBridge/KindleConnection.cs` | One Kindle connection with a single writer and per-key coalescing. |
| `src/KindleBridge/KindleDevice.cs` | Joins a connection with its Macro Deck device session. |
| `src/KindleBridge/KindleProtocol.cs` | The JSON line protocol shared with the Go client. |
| `src/KindleBridge/KindleDiscovery.cs` | UDP discovery answers. |
| `src/KindleBridge/KindlePairing.cs` | Pairing codes and rate limits. |
| `src/KindleBridge/DeckGestures.cs` | Folder swipes in the same way as the Companion app. |
| `tests/KindleBridge.Tests/` | Integration, pairing and gesture tests. |

[AGENTS.md](AGENTS.md) holds the general rules for Macro Deck 3 plugins that this project was started
from.

## License

[MIT](LICENSE)
