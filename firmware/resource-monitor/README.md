# resource-monitor

Publishes the state of the Raspberry Pi and its onboard sensors to MQTT, and registers them in Home Assistant.

## Topics

All topics are under `<baseTopic><deviceName>/resource-monitor/`.

| Source | Topics | Enabled by |
|---|---|---|
| Service | `status` (`online` or `offline`) | always |
| Raspberry Pi | `core/temperature` (°C), `core/load` (%), `core/disk/usage` (%), `ip` (address on the local network) | always |
| BME280, I2C address `0x76` | `temperature` (°C), `humidity` (%) | `bme280` |
| INA219 | `voltage` (V), `current` (A), `power` (W) | `ina219` |
| Tamper switch, GPIO 17 (BCM) | `tamper` (`ON` when the pin is low, otherwise `OFF`) | `tamper` |

Readings are published every 60 seconds, the tamper state when it changes and after every connection to the broker, and the IP address after every connection. If the broker is not available, the service keeps trying to connect.

## Configuration

Copy `settings.ini.example` to `settings.ini` and edit it:

| Section | Keys |
|---|---|
| `logger` | `logLevel`: a Python log level such as `INFO` |
| `mqtt` | `host`, `port`, `username`, `password`; `baseTopic`, which must end with `/`. The connection always uses TLS. |
| `rpi` | `deviceName`: name of this Pi, used in topics and in Home Assistant |
| `sensors` | `bme280`, `ina219`, `tamper`: `on` or `off` |

## Run on the Pi

You need Python 3.9 and [Pipenv](https://pipenv.pypa.io/). Run these in this directory, because `settings.ini` is read from the working directory:

```sh
pipenv sync
pipenv run python src/main.py
```

## Run in Docker

The image expects the settings at `/usr/src/settings.ini`; [docker-compose.yaml](../docker-compose.yaml) mounts them there. The container uses the network of the Pi (`network_mode: host`); otherwise `ip` would show the internal address of the container. The I2C sensors and the tamper switch need access to the hardware of the Pi: set `RESOURCE_MONITOR_PRIVILEGED=true` in the `.env` of that gateway.

See the [main README](../../README.md) for the image build and deployment.
