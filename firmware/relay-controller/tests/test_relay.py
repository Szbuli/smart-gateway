#!/usr/bin/env python3
"""Tests the real code of the relays, with a simulated EEPROM and clock.

Needs the arm-none-eabi toolchain and "pip install unicorn".
"""

import csv
import pathlib
import re
import struct
import sys
import unittest

from unicorn import UC_ARCH_ARM, UC_HOOK_MEM_READ, UC_HOOK_MEM_WRITE, UC_MODE_MCLASS, UC_MODE_THUMB, Uc
from unicorn.arm_const import UC_ARM_REG_MSP, UC_ARM_REG_SP, UC_CPU_ARM_CORTEX_M3

FOLDER = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(FOLDER / "tools"))
from build import CONTROLLER  # noqa: E402
from controller import SLOTS  # noqa: E402

RAM, PORTS = 0x20000000, 0x50000000
TIMEOUT, MESSAGE, CHECK, BUS_RECOVERED = range(4)
OFF, ON = b"\0", b"\1"
ALL_OFF = [(relay, 0) for relay in range(1, 6)]

CAN_IDS = {name: int(value) for name, value in re.findall(
    r"#define\s+RELAY_CONTROLLER_(\w+)\s+(\d+)", (CONTROLLER.app / "Inc/CAN/can-ids.h").read_text())}
FACTORY_RESET = CAN_IDS["FACTORY_RESET"]


def set_relay(relay):
    return CAN_IDS["SET_RELAY_1"] + relay - 1


def state(relay):
    return CAN_IDS["RELAY_1_STATE"] + relay - 1


def auto_off(relay):
    return CAN_IDS["RELAY_1_AUTO_OFF"] + relay - 1


def power_outage_memory(relay):
    return CAN_IDS["RELAY_1_POWER_OUTAGE_MEMORY"] + relay - 1


def seconds(number):
    return struct.pack(">H", number)


def build_image():
    source = CONTROLLER.app / "Src"
    return CONTROLLER.build_test("test-relay", [
        FOLDER / "tests/relay.c", source / "relay/relay.c", source / "CAN/can_support.c",
        source / "config/home_config.c", source / "eeprom/eeprom.c"])[0]


class Board:
    """The EEPROM keeps its content in the restarts. An empty one returns 0xFF, like a new chip."""

    def __init__(self, image):
        self.image = image
        self.memory = {CONTROLLER.read_define("ADDRESS_DEVICE_ID_PART_0"): 5,
                       CONTROLLER.read_define("ADDRESS_DEVICE_ID_PART_1"): 0}

    def run(self, duration, messages=(), recovered=(), started=0, tick=1000, eeprom_fails=False):
        """Starts the board. Messages are (second, topic ID, data)."""
        self.started, self.tick, self.eeprom_fails = started, tick, eeprom_fails
        self.now = self.writes = self.suspended = 0
        self.restarted = self.start_failed = False
        self.sent, self.switched, self.on = [], [], set()
        self.events = []
        for second in range(duration + 1):
            self.events += [(second, MESSAGE, *message[1:]) for message in messages if message[0] == second]
            self.events += [(second, BUS_RECOVERED)] * (second in recovered)
            self.events += [(second, CHECK), (second, TIMEOUT)]

        uc = Uc(UC_ARCH_ARM, UC_MODE_THUMB | UC_MODE_MCLASS)
        uc.ctl_set_cpu_model(UC_CPU_ARM_CORTEX_M3)
        uc.mem_map(0x08000000, 64 * 1024)
        uc.mem_write(SLOTS["a"], self.image)
        uc.mem_map(RAM, 20 * 1024)
        uc.mem_map(PORTS, 0x1000)
        uc.hook_add(UC_HOOK_MEM_READ, self.on_read, begin=PORTS, end=PORTS + 0xFFF)
        uc.hook_add(UC_HOOK_MEM_WRITE, self.on_write, begin=PORTS, end=PORTS + 0xFFF)
        stack, reset = struct.unpack("<II", self.image[:8])
        uc.reg_write(UC_ARM_REG_MSP, stack)
        uc.reg_write(UC_ARM_REG_SP, stack)
        uc.emu_start(reset | 1, 0xFFFFFFFF, timeout=30_000_000)
        if self.events and not self.restarted and not self.start_failed:
            raise AssertionError("the firmware stopped")
        return self

    def on_read(self, uc, access, address, size, value, _):
        port = address - PORTS
        if port == 0x00:
            answer = self.eeprom_fails
        elif port == 0x08:
            answer = self.memory.get(self.address, 0xFF)
        elif port == 0x14:
            if not self.events:
                uc.emu_stop()
                return
            self.now, self.event, *self.message = self.events.pop(0)
            answer = self.event
        elif port == 0x18:
            answer = self.message[0]
        elif port == 0x1C:
            answer = len(self.message[1])
        elif port == 0x20:
            answer = int.from_bytes(self.message[1], "little")
        elif port == 0x24:
            if self.event == CHECK and not self.suspended:
                raise AssertionError("a command could arrive during the check")
            answer = (self.started + self.now * self.tick) & 0xFFFFFFFF
        else:
            raise AssertionError(f"unexpected read of {address:#x}")
        uc.mem_write(address, struct.pack("<I", answer))

    def on_write(self, uc, access, address, size, value, _):
        port = address - PORTS
        if port == 0x04:
            self.address = value
        elif port == 0x08:
            self.memory[self.address] = value
            self.writes += 1
        elif port == 0x0C:
            self.restarted = True
            uc.emu_stop()
        elif port == 0x10:
            self.start_failed = True
            uc.emu_stop()
        elif port == 0x28:
            self.suspended = value
        elif port == 0x2C:
            relay, on = (value & 0xFFFF).bit_length() - 1, value >> 16
            self.switched.append((self.now, relay, on))
            (self.on.add if on else self.on.discard)(relay)
        elif port == 0x30:
            self.value = value
        elif port == 0x34:
            self.sent.append((self.now, value, self.value))

    def reports(self, second):
        return [(topic - state(1) + 1, value) for time, topic, value in self.sent if time == second]


class RelayTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.image = build_image()

    def setUp(self):
        self.board = Board(self.image)

    def test_ids_match_the_gateway(self):
        with open(FOLDER.parent / "mqtt-gateway/config.csv", newline="") as file:
            topics = {int(row["can-id"]): row["mqtt-topic"] for row in csv.DictReader(file)}
        for relay in range(1, 6):
            for topic_id, name in ((set_relay(relay), "set"), (state(relay), "state"), (auto_off(relay), "auto_off"),
                                   (power_outage_memory(relay), "power_outage_memory")):
                self.assertEqual(topics[topic_id], f"smarthome/relay_controller/${{deviceId}}/relay/{relay}/{name}")
        self.assertTrue(topics[CAN_IDS["HA_NUMBER_CONFIG"]].startswith("homeassistant/number/"))

    def test_stays_off_and_reports_it_every_minute(self):
        self.board.run(125)
        self.assertEqual(self.board.switched, [])
        self.assertEqual(self.board.writes, 0)
        self.assertEqual({time for time, _, _ in self.board.sent}, {0, 60, 120})
        for second in (0, 60, 120):
            self.assertEqual(self.board.reports(second), ALL_OFF)

    def test_reports_the_state_after_every_command(self):
        self.board.run(6, [(1, set_relay(1), ON), (2, set_relay(5), b"\7"), (3, set_relay(1), ON), (4, set_relay(1), OFF)])
        self.assertEqual(self.board.switched, [(1, 1, 1), (2, 5, 1), (3, 1, 1), (4, 1, 0)])
        self.assertEqual([self.board.reports(second) for second in range(1, 6)], [[(1, 1)], [(5, 1)], [(1, 1)], [(1, 0)], []])
        self.assertEqual(self.board.writes, 0)

    def test_reports_everything_after_the_bus_recovered(self):
        self.board.run(80, [(1, set_relay(3), ON)], recovered=(10,))
        for second in (10, 70):
            self.assertEqual(self.board.reports(second), [(1, 0), (2, 0), (3, 1), (4, 0), (5, 0)])
        self.assertEqual(self.board.reports(60), [])

    def test_switches_off_at_the_limit(self):
        for started in (0, 2**32 - 5000):
            with self.subTest(started=started):
                board = Board(self.image).run(30, [(0, auto_off(2), seconds(10)), (1, set_relay(2), ON), (1, set_relay(3), ON)],
                                              started=started)
                self.assertEqual(board.switched, [(1, 2, 1), (1, 3, 1), (11, 2, 0)])
                self.assertEqual(board.reports(11), [(2, 0)])

    def test_supports_limits_above_255_seconds(self):
        self.board.run(310, [(0, auto_off(1), seconds(300)), (1, set_relay(1), ON)])
        self.assertEqual(self.board.switched, [(1, 1, 1), (301, 1, 0)])

    def test_a_repeated_command_restarts_the_limit(self):
        self.board.run(30, [(0, auto_off(1), seconds(10)), (1, set_relay(1), ON), (8, set_relay(1), ON)])
        self.assertEqual(self.board.switched[-1], (18, 1, 0))

    def test_a_changed_limit_applies_at_once(self):
        self.board.run(30, [(0, set_relay(1), ON), (20, auto_off(1), seconds(5))])
        self.assertEqual(self.board.switched, [(0, 1, 1), (20, 1, 0)])
        self.board.run(30, [(0, set_relay(1), ON), (3, auto_off(1), seconds(0))])
        self.assertEqual(self.board.on, {1})

    def test_keeps_the_limit_after_a_restart(self):
        self.board.run(1, [(0, auto_off(4), seconds(600))])
        self.assertEqual(self.board.writes, 2)
        self.board.run(605, [(0, auto_off(4), seconds(600)), (1, set_relay(4), ON)])
        self.assertEqual(self.board.writes, 0)
        self.assertEqual(self.board.switched, [(1, 4, 1), (601, 4, 0)])

    def test_an_empty_eeprom_means_no_limit(self):
        hour = 3600 * 1000
        self.board.run(48, [(0, set_relay(1), ON)], tick=hour)
        self.assertEqual(self.board.on, {1})

    def test_the_highest_limit_is_not_mistaken_for_an_empty_eeprom(self):
        self.board.run(1, [(0, auto_off(1), seconds(65535))])
        address = CONTROLLER.read_define("ADDRESS_RELAYS")
        self.assertEqual((self.board.memory[address], self.board.memory[address + 1]), (0xFF, 0xFE))
        self.board.run(1, [(0, auto_off(1), seconds(65535))])
        self.assertEqual(self.board.writes, 0)

    def test_a_restart_switches_off_the_relays_without_memory(self):
        self.board.run(3, [(0, power_outage_memory(2), ON), (1, set_relay(1), ON), (1, set_relay(2), ON)])
        self.board.run(3)
        self.assertEqual(self.board.switched, [(0, 2, 1)])
        self.assertEqual(self.board.reports(0), [(1, 0), (2, 1), (3, 0), (4, 0), (5, 0)])
        self.assertEqual(self.board.writes, 0)

    def test_remembers_only_the_last_state(self):
        self.board.run(3, [(0, power_outage_memory(1), ON), (1, set_relay(1), ON), (2, set_relay(1), OFF)])
        self.assertEqual(self.board.run(3).switched, [])

    def test_remembers_a_relay_that_was_already_on(self):
        self.board.run(3, [(0, set_relay(1), ON), (1, power_outage_memory(1), ON)])
        self.assertEqual(self.board.run(3).on, {1})

    def test_forgets_the_state_when_the_memory_is_switched_off(self):
        self.board.run(3, [(0, power_outage_memory(1), ON), (1, set_relay(1), ON), (2, power_outage_memory(1), OFF)])
        self.assertEqual(self.board.on, {1})
        self.assertEqual(self.board.run(3).switched, [])

    def test_does_not_restore_a_relay_that_the_limit_switched_off(self):
        settings = [(0, auto_off(1), seconds(5)), (0, power_outage_memory(1), ON)]
        self.board.run(10, settings + [(1, set_relay(1), ON)])
        self.assertEqual(self.board.run(10).switched, [])

    def test_a_restored_relay_has_a_limit_too(self):
        settings = [(0, auto_off(1), seconds(5)), (0, power_outage_memory(1), ON)]
        self.board.run(3, settings + [(1, set_relay(1), ON)])
        self.assertEqual(self.board.run(10).switched, [(0, 1, 1), (5, 1, 0)])

    def test_ignores_invalid_messages(self):
        unused = [set_relay(1) - 2, set_relay(6), state(1), state(5), auto_off(6), power_outage_memory(6)]
        self.board.run(3, [(1, topic, b"\1\1") for topic in unused]
                       + [(1, set_relay(1), b""), (1, auto_off(1), b"\1"), (1, power_outage_memory(1), b"")])
        self.assertEqual((self.board.switched, self.board.writes), ([], 0))

    def test_factory_reset_clears_the_settings(self):
        self.board.run(3, [(0, auto_off(1), seconds(5)), (0, power_outage_memory(2), ON), (1, set_relay(2), ON)])
        self.assertTrue(self.board.run(3, [(1, FACTORY_RESET, ON)]).restarted)
        self.assertEqual(self.board.run(3).switched, [])
        self.board.run(10, [(0, set_relay(1), ON)])
        self.assertEqual(self.board.on, {1})

    def test_reports_that_the_settings_cannot_be_read(self):
        self.assertTrue(self.board.run(3, eeprom_fails=True).start_failed)


if __name__ == "__main__":
    unittest.main()
