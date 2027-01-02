# Smart home

A Raspberry Pi based smart home gateway, and the boards and firmware of its CAN bus devices. The gateway connects custom CAN bus devices ([sensor](firmware/sensor-controller/README.md) and [relay](firmware/relay-controller/README.md) controllers) and Zigbee devices to an MQTT broker, and registers them in Home Assistant through MQTT discovery.

```mermaid
flowchart LR
  can[CAN devices] <--> gw[mqtt-gateway]
  zigbee[Zigbee devices] <--> z2m[zigbee2mqtt]
  sensors[Pi status and onboard sensors] --> rm[resource-monitor]
  subgraph pi[Raspberry Pi]
    gw
    z2m
    rm
  end
  gw <--> broker[MQTT broker]
  z2m <--> broker
  rm --> broker
  broker <--> ha[Home Assistant]
```

## Repository layout

| Path | Contents |
|---|---|
| [firmware/mqtt-gateway](firmware/mqtt-gateway/README.md) | Go service that translates between CAN and MQTT |
| [firmware/resource-monitor](firmware/resource-monitor/README.md) | Go service that publishes Pi status and sensor readings |
| [firmware/zigbee2mqtt](firmware/zigbee2mqtt) | Example configuration for the stock [Zigbee2MQTT](https://www.zigbee2mqtt.io/) image |
| [firmware/docker-compose.yaml](firmware/docker-compose.yaml) | Runs the services on the Pi |
| [firmware/sensor-controller](firmware/sensor-controller/README.md) | Firmware of the 15-input sensor board |
| [firmware/relay-controller](firmware/relay-controller/README.md) | Firmware of the 5-channel relay board |
| [firmware/stm32-common](firmware/stm32-common/README.md) | Bootloader, update code and build script of the two controllers |
| [board](board) | Eagle design files of the [Raspberry Pi header board](board/gateway/README.md), the sensor controller and the relay controller |
| [firmware/gateway-updater](firmware/gateway-updater/README.md) | Go service that updates a gateway and its CAN devices every night from the compose file on `master` |
| [docs](docs) | [Installation guide](docs/raspberry-pi-setup.md), [CAN protocol](docs/can-protocol.md) and [firmware update over CAN](docs/can-ota.md) |

## Hardware

The [header board](board/gateway/README.md) powers the Pi from 12 V and connects it to the CAN bus. It also carries a power monitor and a temperature and humidity sensor.

Zigbee needs a separate USB adapter. The example configuration is for a CC2652R and expects it at `/dev/ttyUSB0`.

## Deploy

[Set up a gateway on a Raspberry Pi](docs/raspberry-pi-setup.md) describes the installation step by step, from the empty SD card to the running services.

### Operate

Run these in `~/smart-gateway` on the Pi:

```sh
sudo docker compose up --detach              # start, or apply new image versions
sudo docker compose logs -f -t               # follow the logs
sudo docker compose restart zigbee2mqtt      # restart one service
```

## Release images

Each service has a `VERSION` file, which holds the version of its image. The service also reports this version to Home Assistant.

1. Raise `VERSION` in the pull request that changes the service. GitHub Actions builds and tests the images of every such pull request, and warns if a service changed but its version is already published.
2. Merge the pull request. GitHub Actions publishes the new version and `latest` to [Docker Hub](https://hub.docker.com/u/szbuli), and tags the commit, for example `resource-monitor-v1.0.1`.
3. Set the version in `firmware/docker-compose.yaml`, in the same pull request or in a later one. After the merge, the gateways with [automatic updates](docs/raspberry-pi-setup.md#7-turn-on-automatic-updates) install it the next night. To try the image on one gateway first, change this file later and see [Try another version](firmware/gateway-updater/README.md#try-another-version).

The firmware of the CAN devices is released in the same way. Its version is in `home_config.h`, GitHub Actions creates a [release](https://github.com/Szbuli/smarthome/releases) such as `relay-controller-v1.2.0`, and the version to install is under `x-can-firmware` in `firmware/docker-compose.yaml`.

[Renovate](https://docs.renovatebot.com) opens pull requests for new versions of the Go modules, the base images, Zigbee2MQTT and the GitHub Actions on the first weekend of each month, and at once if a used version has a known vulnerability. Its settings are in [renovate.json](.github/renovate.json). A pull request for a service also raises its version, so merging it updates the gateways the next night. If a service has two open pull requests, merge the second one only after Renovate updated it, because both raise to the same version until then. Only `gateway-updater` has to be [updated by hand](firmware/gateway-updater/README.md). Read the release notes of Zigbee2MQTT before you merge it, because no test covers it.

Publishing the images needs a Docker Hub access token with write permission, stored in the repository as the Actions secret `DOCKERHUB_TOKEN`.

To build an image by hand, run this in the directory of the service:

```sh
docker buildx build --platform linux/arm64 -t szbuli/<service>:test .
```

## License

[MIT](LICENSE)
