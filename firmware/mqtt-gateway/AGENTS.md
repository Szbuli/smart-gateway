# mqtt-gateway

Go service that bridges CAN and MQTT. Usage and configuration are in [README.md](README.md); shared conventions are in the [root AGENTS.md](../../AGENTS.md).

## Commands

```sh
gofmt -l .
go vet ./...
go test -coverpkg=./... -coverprofile=cover.out ./...
go tool cover -func=cover.out
```

Opening a CAN socket works only on Linux, where `internal/can/socket_linux_test.go` tests it on a virtual interface. This needs `can-utils`, and the name of the interface in `TEST_CAN_INTERFACE`:

```sh
sudo modprobe vcan
sudo ip link add vcan0 type vcan
sudo ip link set vcan0 up
TEST_CAN_INTERFACE=vcan0 go test ./...
```

Keep the total test coverage above 95%. `internal/mqtt/client_test.go` starts a real MQTT broker in the test process, so test the behaviour of the connection there.

## Structure

| Package | Content |
|---|---|
| `main` | command line, wiring of the packages |
| `internal/can` | CAN frames, socket, receiving and sending |
| `internal/mqtt` | broker connection, outbox, connection of each CAN device |
| `internal/config` | `mqtt.properties` and `deviceTypes.json` |
| `internal/routing` | `config.csv` and the converters |
| `internal/gateway` | bridge between CAN and MQTT, discovery, heartbeats, statistics |

`can`, `config` and `routing` import no other package of the gateway, `mqtt` only `config`. `can` and `mqtt` report errors through a callback, so that they do not depend on the statistics.

## Data flow

- CAN to MQTT: `can.Receive` → `Gateway.HandleCAN` → converter, `Heartbeats` or `publishDiscovery` → `mqtt.Client.Publish`
- MQTT to CAN: `mqtt.Client` → `Gateway.HandleMQTT` → `CANQueue` → `can.Sender`

The gateway subscribes to every topic in `config.csv` except the `heartbeat`, `config/*` and `ignore` rows, using `noLocal` so that it does not receive its own messages. This needs MQTT 5.

Every gateway receives the messages of every location. To keep the measurements of the other locations off its CAN bus, a gateway adds the user property `sender` to the messages that it publishes, and ignores a live message that has it. Some brokers deliver user properties only if the client sets `RequestProblemInfo`. The gateway does not ignore retained messages, because those are settings that the devices need. The topic cannot decide this: a device also sends its counter on `set_count`, which is a command when it comes from Home Assistant.

`Heartbeats` opens a separate MQTT connection for each CAN device, so that each has its own last will. If the gateway dies, the broker marks every device offline. The gateway relies on this when it stops, and exits without closing the connections. When a device falls silent, its connection is closed with reason code 4, which makes the broker publish the last will. If the broker is unreachable then, the connection stays until it can be closed this way.

The client IDs are fixed. After a power cut the broker therefore replaces the old connections at once. With random IDs it would publish their last wills later, over the new `online`.

While the broker is unreachable, the outbox keeps only the latest message of each topic. While connected it keeps every message, so that short pulses are not lost.

A command that cannot be sent to the CAN bus is dropped, after one attempt on a new socket. Never keep commands until the bus works again: a relay would switch at an unexpected time. Only the values of `retain=true` topics are sent again, because they are settings. If the interface is up but no device acknowledges, a few frames still wait in the kernel; the small send buffer of the socket limits their number.

## Memory

The Pi Zero 2 W has 512 MB for all services, so keep the memory use low. The MQTT library allocates a buffer of `ReceiveMaximum` messages for every connection, 512 KB with the default value. That is why `brokerConfig` sets a small one.

## CAN protocol

[docs/can-protocol.md](../../docs/can-protocol.md) describes the frames and the discovery payload. `config.csv` is the authoritative list of topic IDs and payload types; other lists, including the device firmware, have to follow it.

**uint16 values have a different byte order in each direction.** The devices send them big-endian, but read the device ID that the gateway sends on topics 14 and 100 little-endian. The firmware of both controllers does this, so do not make the two directions of `uint16ToNumber` equal.

`set_count` must not be retained: the broker would send the last count when the gateway starts, and the device would lose what it counted in the meantime.

The topic IDs of the firmware update must stay `ignore`. With a value converter the gateway would subscribe to their topic, and anyone on the broker could send update commands to the devices.

## Common changes

- **New entity on an existing device:** add rows to `config.csv`: one for the state topic and, if none fits, one for discovery. No code change is needed.
- **New device type:** add it to `deviceTypes.json`, and add its topics to `config.csv`.
- **New converter:** add it to `converters` in `internal/routing/converter.go`. Add tests and a row to the converter table in the README.
- **New discovery type:** add it to `entityTypes` in `internal/routing/route.go` and to the `switch` in `newEntityOfType`, with a test.
