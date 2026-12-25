# Upstream transport source and license compatibility

This note records license metadata reviewed for the upstream projects referenced by the regional per-device transport work. It is not legal advice. Before copying, linking, modifying or distributing upstream code, have the intended use and distribution model reviewed against the complete license texts.

## Repositories reviewed

| Repository | License observed | Operational note |
| --- | --- | --- |
| `anton48/vk-turn-proxy-ios` | GPL-3.0 | README identifies the project as GPL-3.0. Review GPL obligations for distributed derivative/client binaries and source availability. |
| `amurcanov/proxy-turn-vk-android` | GPL-3.0 | The repository README states the project is archived and support has stopped. Its server source is useful as a pinned compatibility reference, not a maintained upstream contract. |
| `amurcanov/csqtt` | PolyForm Noncommercial License 1.0.0 | The repository README states the project is archived. Its LICENSE explicitly requires a separate written license for commercial use. |

Pinned references inspected 2026-12-25:
- iOS client: `anton48/vk-turn-proxy-ios`, commit `5ece87a39c485f336cbf3e7e64c980b69f265d4a` — https://github.com/anton48/vk-turn-proxy-ios/commit/5ece87a39c485f336cbf3e7e64c980b69f265d4a
- WDTT Android/server: `amurcanov/proxy-turn-vk-android`, commit `7355598eae4a359d6874409f3437768f3548565b` — https://github.com/amurcanov/proxy-turn-vk-android/commit/7355598eae4a359d6874409f3437768f3548565b
- CSQTT license: https://github.com/amurcanov/csqtt/blob/main/LICENSE
- CSQTT README: https://github.com/amurcanov/csqtt/blob/main/README.md

## AlexHost31 integration boundary

AlexHost31 includes subscription and billing functionality. Do not copy, port, link or distribute CSQTT code in a paid/commercial service unless the required separate written commercial license has been obtained and reviewed. Do not assume that a publicly available repository or binary grants commercial-use rights.

The GPL-3.0 repositories are not equivalent to the PolyForm Noncommercial repository. GPL-3.0 permits commercial distribution subject to its conditions; it does not mean proprietary closed-source redistribution is automatically permitted. Review the complete license and distribution model before using upstream code in a client or server binary.

Protocol interoperability can be implemented independently from source copying only after the wire contract is pinned and tested. Keep source-derived facts and clean-room implementation boundaries documented. Do not copy implementation code from a source whose license does not permit the intended use.

This note does not add third-party source code, change dependencies, enable a protocol, or authorize deployment.
