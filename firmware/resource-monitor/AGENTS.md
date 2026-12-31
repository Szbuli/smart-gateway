# resource-monitor

Go service that publishes Raspberry Pi status and sensor readings to MQTT. Usage and configuration are in [README.md](README.md); shared conventions are in the [root AGENTS.md](../../AGENTS.md).

## Commands

```sh
gofmt -l .
go vet ./...
go test -coverpkg=./... -coverprofile=cover.out ./...
go tool cover -func=cover.out
```

Keep the total test coverage above 95%. The tests replace the I2C chips and the tamper pin with fakes. Try a change of `internal/sensor` on a Pi that has the sensor, and say so if you could not.

## Structure

| Package | Content |
|---|---|
| `main` | wiring of the packages |
| `internal/config` | `settings.ini` |
| `internal/mqtt` | broker connection |
| `internal/sensor` | state of the Pi, BME280, INA219 and the tamper switch |
| `internal/monitor` | schedule, smoothing, publishing and Home Assistant discovery |

`Monitor.Run` is a single loop that reads the sensors, handles the tamper switch and publishes. Send new events to it through a channel, so that nothing else has to be locked.

## Keep in mind

- Messages published while offline are lost. Everything that is not published regularly has to be sent after every connection, in the `Connections` case of `Monitor.Run`.
- `internal/monitor/testdata/discovery.json` holds the expected discovery messages. The entities in Home Assistant depend on them.
- `gateway-updater` reads the `mqtt` and `rpi` sections of the same `settings.ini` with its own parser, so keep the two compatible.
- A sensor that fails must not stop the service: a container that restarts all the time overloads the Pi. `Monitor` publishes the state of each sensor under `availability/`, so that Home Assistant does not show an old value as current.
- The INA219 settings assume a shunt resistor of 0.1 ohm.
- The Pi Zero 2 W has 512 MB for all services, so keep the memory use low.

## Add a sensor

1. Implement `sensor.Sensor` in a new file of `internal/sensor`. `NewINA219` is an example for I2C. `Quantities` describes the topics and the Home Assistant entities, and `Read` returns the values in the same order.
2. Add an on/off switch to `[sensors]` in `settings.ini.example` and to `config.Settings`. A missing switch means off.
3. Create the sensor in `splitSensors` in `main.go`.
4. Update the tables in the README.
