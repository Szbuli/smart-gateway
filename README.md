# Smart gateway

A Raspberry Pi based smart home gateway. It connects custom CAN bus devices (alarm and relay controllers) and Zigbee devices to an MQTT broker, and registers them in Home Assistant through MQTT discovery.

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
| [firmware/mqtt-gateway](firmware/mqtt-gateway/README.md) | Java service that translates between CAN and MQTT |
| [firmware/resource-monitor](firmware/resource-monitor/README.md) | Python service that publishes Pi status and sensor readings |
| [firmware/zigbee2mqtt](firmware/zigbee2mqtt) | Example configuration for the stock [Zigbee2MQTT](https://www.zigbee2mqtt.io/) image |
| [firmware/docker-compose.yaml](firmware/docker-compose.yaml) | Runs the three services on the Pi |
| [board](board/README.md) | Eagle design files of the Raspberry Pi header board |
| [docs](docs) | [Installation guide](docs/raspberry-pi-setup.md) and [CAN protocol](docs/can-protocol.md) |

## Hardware

The [header board](board/README.md) powers the Pi from 12 V and connects it to the CAN bus. It also carries a power monitor and a temperature and humidity sensor.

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

GitHub Actions builds the images. Every pull request that changes a service builds and tests both images without publishing them.

To release a new version of one service, tag the commit on `master` with the service name and the version:

```sh
git tag resource-monitor-v1.0.1
git push origin resource-monitor-v1.0.1
```

This publishes `szbuli/resource-monitor:1.0.1` and `:latest` to Docker Hub. The service reports the same version to Home Assistant. Then set the new version in `firmware/docker-compose.yaml`.

Publishing needs a Docker Hub access token with write permission, stored in the repository as the Actions secret `DOCKERHUB_TOKEN`.

### Build an image by hand

Run this in the directory of the service. Without the build argument, the service reports its version as `dev`.

```sh
docker buildx build --platform linux/arm64 --build-arg VERSION=<version> -t szbuli/<service>:<version> .
```

## License

[MIT](LICENSE)
