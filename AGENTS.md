# Smart gateway

Raspberry Pi gateway that connects CAN and Zigbee devices to Home Assistant over MQTT. See [README.md](README.md) for the architecture and deployment.

Two subprojects contain code, and each has its own `AGENTS.md`. Read it before you change anything there:

- `firmware/mqtt-gateway`: Java, Gradle
- `firmware/resource-monitor`: Python, Pipenv

`firmware/zigbee2mqtt` is only an example configuration. `board/` holds Eagle files; do not edit them as text.

## Shared conventions

- Both services publish under `<base topic>/<device name>/<service name>/...`, for example `smarthome/rpi/dev/mqtt-gateway/status`. The CAN devices have their own topics, defined in `firmware/mqtt-gateway/config.csv`.
- Status topics carry `online` or `offline`, retained. `offline` is also the MQTT last will.
- Home Assistant discovery messages go to `homeassistant/<component>/<node>/<object>/config`, retained. An entity's `unique_id` is its state topic, so renaming a topic creates a new entity in Home Assistant.
- Broker connections always use TLS with the default trust store.

## Versions

`firmware/<service>/VERSION` is the only source of a service's version: the image tag, the git tag and the version in Home Assistant all come from it. `firmware/docker-compose.yaml` is separate. It holds the released version that the gateways should run.

Raise `VERSION` in every pull request that changes what is in the image. Merging it to `master` publishes the image. Change the compose file only after the new image was tried on a gateway.

## Boundaries

- Never commit `mqtt.properties`, `settings.ini` or `configuration.yaml`. They hold credentials and are git-ignored. When you add a setting, add it to the matching example file with a placeholder value.
- Do not push Docker images or release tags by hand, and do not deploy to a Pi unless asked.
- The firmware of the CAN devices is not in this repository. CAN IDs, payload layouts and byte order are a contract with it, described in [docs/can-protocol.md](docs/can-protocol.md). `config.csv` is the authoritative ID list. Ask before changing any of these.
