# Raspberry Pi header board

Board that plugs onto the 40-pin header of a Raspberry Pi. It powers the Pi from 12 V and connects it to the CAN bus. The design files are for Autodesk Eagle.

| File | Contents |
|---|---|
| `rpi-header-can-pwr.sch` | schematic |
| `rpi-header-can-pwr.brd` | layout |

## Main parts

- MCP2515 CAN controller with an 8 MHz crystal, and an SN65HVD232 transceiver
- ST1S10 step-down converter, 12 V to 5 V
- INA219 power monitor with a 0.1 Ω shunt on the 12 V input
- BME280 temperature and humidity sensor
- RFM69HCW radio; no software in this repository uses it

The board has a fixed 120 Ω termination resistor (R11) between CAN_H and CAN_L, so put the gateway at one end of the bus.

## Connectors

| Connector | Use |
|---|---|
| J4 | 12 V input |
| X1 (RJ45) | CAN bus: pin 1 CAN_H, pin 2 CAN_L, pins 4-6 fused 12 V for the devices, pins 3, 7 and 8 GND |
| J2 | tamper switch |
| J7 | fused 12 V load switched by GPIO 18, such as a fan; no software in this repository controls it |

## Raspberry Pi pins

GPIO numbers are BCM numbers.

| Function | Pins |
|---|---|
| CAN controller | SPI0 with CE0, interrupt on GPIO 12 |
| Radio | SPI0 with CE1, DIO0 on GPIO 24, DIO1 on GPIO 23, DIO2 on GPIO 22, reset on GPIO 16 |
| INA219, BME280 | I2C (SDA and SCL) |
| Tamper switch | GPIO 17 |
| Switched output (J7) | GPIO 18 |

## ST1S10 output voltage

Two feedback resistors set the output of the converter. R1 and R2 are the names used in its data sheet.

| Output | R1 | R2 |
|---|---|---|
| 5 V, used here (R3 and R2 on the schematic) | 100 kΩ | 19.1 kΩ |
| 3.3 V | 47 kΩ | 15 kΩ |
