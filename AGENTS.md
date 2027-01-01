# Smart gateway

Raspberry Pi gateway that connects CAN and Zigbee devices to Home Assistant over MQTT, and the firmware of the CAN devices. See [README.md](README.md) for the architecture and deployment.

Six subprojects contain code, and each has its own `AGENTS.md`. Read it before you change anything there:

- `firmware/mqtt-gateway`: Go
- `firmware/resource-monitor`: Go
- `firmware/gateway-updater`: Go
- `firmware/sensor-controller`: C, for an STM32
- `firmware/relay-controller`: C, for an STM32
- `firmware/stm32-common`: C and Python, shared by the two controllers

`firmware/can-ota` is a Python script that runs on the gateway by hand, without a Docker image or a `VERSION`. `tests/test_ota.py` of both controllers tests it.

`firmware/zigbee2mqtt` is only an example configuration. `board/` holds Eagle files; do not edit them as text.

## Shared conventions

- The services publish under `<base topic>/<device name>/<service name>/...`, for example `smarthome/rpi/dev/mqtt-gateway/status`. The CAN devices have their own topics, defined in `firmware/mqtt-gateway/config.csv`.
- Status topics carry `online` or `offline`, retained. `offline` is also the MQTT last will.
- Home Assistant discovery messages go to `homeassistant/<component>/<node>/<object>/config`, retained. An entity's `unique_id` is its state topic, so renaming a topic creates a new entity in Home Assistant.
- Broker connections always use TLS with the default trust store.

## Versions

This is about the services. The firmware of the CAN devices has its version in `home_config.h`.

`firmware/<service>/VERSION` is the only source of a service's version: the image tag, the git tag and the version in Home Assistant all come from it. `firmware/docker-compose.yaml` is separate. It holds the released version that the gateways should run, and `gateway-updater` installs every change of it on `master` the next night.

Raise `VERSION` in every pull request that changes what is in the image. Merging it to `master` publishes the image. The compose file can change in the same pull request, because the gateways install it only at night, when the image is already published.

## Boundaries

- Never commit `mqtt.properties`, `settings.ini`, `configuration.yaml` or `.env`. They hold credentials or local settings and are git-ignored. When you add a setting, add it to the matching example file with a placeholder value.
- Treat a change of `firmware/docker-compose.yaml` as a deployment to every gateway. Settings of a single gateway belong in its `.env`.
- Do not push Docker images or release tags by hand, and do not deploy to a Pi unless asked.
- CAN IDs, payload layouts and byte order are a contract between `mqtt-gateway` and the firmware of the CAN devices, described in [docs/can-protocol.md](docs/can-protocol.md). `config.csv` is the authoritative ID list, and `can-ids.h` of each controller repeats its part. Installed boards keep the old contract until their firmware is updated. Ask before changing any of these.
