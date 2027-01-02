# CAN protocol

How the CAN devices and `mqtt-gateway` talk to each other.

[`config.csv`](../firmware/mqtt-gateway/config.csv) is the authoritative list of CAN topic IDs, MQTT topics and payload types. If the firmware of a device or another document differs from it, `config.csv` is right.

## Frames

The bus runs at 500 kbit/s. Every message is a data frame with a 29-bit extended ID:

| Bits | Field | Meaning |
|---|---|---|
| 28-16 (13 bits) | topic ID | the `can-id` column of `config.csv` |
| 15-0 (16 bits) | device ID | the sender or addressee; 0 in messages from the gateway on a topic without `${deviceId}` |

`candump` shows the ID in hexadecimal. For example, `000F0005` is topic ID 15, the state of sensor 1, of the sensor controller with device ID 5.

## Topic ID ranges

| IDs | Use |
|---|---|
| 14-53 | sensor controller: states, settings, heartbeat and discovery |
| 70 | sensor controller: discovery of counter sensors |
| 80-94 | sensor controller: counter values |
| 100-124 | relay controller: device ID, commands, settings, heartbeat and discovery |
| 131-146 | relay controller: state of the relays |
| 151-166 | relay controller: time limit of the relays |
| 171-186 | relay controller: power outage memory of the relays |
| 200-214 | sensor controller: setting the counters |
| 300-302 | sensor controller: [firmware update](can-ota.md#protocol), ignored by `mqtt-gateway` |
| 310-312 | relay controller: [firmware update](can-ota.md#protocol), ignored by `mqtt-gateway` |

## Payloads

The payload depends on the `converter` column. The [mqtt-gateway README](../firmware/mqtt-gateway/README.md#configcsv) describes the value converters.

The new device ID that the gateway sends on topics 14 and 100 is little-endian. Every other number of more than one byte is big-endian.

A device announces each of its entities to Home Assistant with a discovery message (`config/*` converters):

| Bytes | Meaning |
|---|---|
| 0-2 | firmware version: major, minor, patch |
| 3 | device type, looked up in `deviceTypes.json` |
| 4-5 | CAN topic ID of the entity's state topic, big-endian; also used as `sensorId` |
| 6-7 | optional: CAN topic ID of the availability topic, big-endian |

A 0 in the first byte requests removal of the entity: the gateway publishes an empty discovery message.

A device is shown as online while its heartbeat messages arrive, and as offline after about 70 seconds without one.

## Bit timing for 500 kbit/s

Settings for the STM32 microcontrollers used in the devices. Segment 1 includes the propagation segment.

| CAN clock | Prescaler | Time quanta | Segment 1 | Segment 2 | Sample point |
|---|---|---|---|---|---|
| 36 MHz (STM32F1) | 4 | 18 | 15 | 2 | 88.9% |
| 36 MHz (STM32F1) | 6 | 12 | 10 | 1 | 91.7% |
| 36 MHz (STM32F1) | 8 | 9 | 7 | 1 | 88.9% |
| 36 MHz (STM32F1) | 9 | 8 | 6 | 1 | 87.5% |
| 42 MHz (STM32F4) | 6 | 14 | 11 | 2 | 85.7% |
| 42 MHz (STM32F4) | 7 | 12 | 10 | 1 | 91.7% |

With the 8 MHz crystal of the header board, Linux chooses 8 time quanta and a 75% sample point for the gateway itself.
