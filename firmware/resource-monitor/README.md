# resource-monitor

Publishes the state of the Raspberry Pi and its onboard sensors to MQTT, and registers them in Home Assistant.

## Topics

All topics are under `<baseTopic><deviceName>/resource-monitor/`.

| Source | Topics | Enabled by |
|---|---|---|
| Service | `status` (`online` or `offline`) | always |
| Every reading below except `ip` | `availability/<name>` (`online` or `offline`), where the name is `core-temperature`, `core-load`, `disk-usage`, `bme280`, `ina219` or `tamper` | the sensor |
| Raspberry Pi | `core/temperature` (°C), `core/load` (%), `core/disk/usage` (%), `ip` (address on the local network) | always |
| BME280, I2C address `0x76` | `temperature` (°C), `humidity` (%) | `bme280` |
| INA219 | `voltage` (V), `current` (A), `power` (W) | `ina219` |
| Tamper switch, GPIO 17 (BCM) | `tamper` (`ON` when the pin is low, otherwise `OFF`) | `tamper` |

Readings are published every 60 seconds, and the tamper state also when it changes. After every connection to the broker the service sends all of them again, together with the IP address. If the broker is not available, the service keeps trying to connect.

If a sensor does not answer, the service writes the error to the log, marks the sensor as unavailable in Home Assistant, and tries again every 5 seconds, or every minute for the tamper switch. If I2C was turned on after the container started, run `sudo docker restart resource-monitor`, because a container sees only the devices that existed at its start.

A sensor that is turned off in `settings.ini` is removed from Home Assistant.

The broker has to support MQTT 5, and the tamper switch needs Linux 5.10 or newer.

## Configuration

Copy `settings.ini.example` to `settings.ini` and edit it:

| Section | Keys |
|---|---|
| `mqtt` | `host`, `port`, `username`, `password`; `baseTopic`, which must end with `/`. The connection always uses TLS. |
| `rpi` | `deviceName`: name of this Pi, used in topics and in Home Assistant |
| `sensors` | `bme280`, `ina219`, `tamper`: `on` or `off` |

## Develop

You need Go 1.27 or newer. The program reads `settings.ini` from the working directory:

```sh
go test ./...
go run .
```

Set your own `deviceName` for this. The broker disconnects a gateway when a second program connects with the same name.

The temperature, the load, the disk usage and the sensors can be read only on Linux. To build the program for a Pi on another computer, run `GOOS=linux GOARCH=arm64 go build`.

## Run in Docker

The image expects the settings at `/usr/src/settings.ini`; [docker-compose.yaml](../docker-compose.yaml) mounts them there. The container uses the network of the Pi (`network_mode: host`); otherwise `ip` would show the internal address of the container. It is `privileged`, because the I2C sensors and the tamper switch need access to the hardware of the Pi.

See the [main README](../../README.md) for the image build and deployment.
