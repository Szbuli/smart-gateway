#!/usr/bin/env python3
"""Tests the real counter, settings and memory code with a faulty memory chip and two tasks.

Needs the arm-none-eabi toolchain and "pip install unicorn".
"""

import pathlib
import struct
import sys
import unittest

from unicorn import UC_ARCH_ARM, UC_HOOK_MEM_READ, UC_HOOK_MEM_WRITE, UC_MODE_MCLASS, UC_MODE_THUMB, Uc
from unicorn.arm_const import UC_ARM_REG_MSP, UC_ARM_REG_SP, UC_CPU_ARM_CORTEX_M3

FIRMWARE = pathlib.Path(__file__).resolve().parent.parent
sys.path.insert(0, str(FIRMWARE / "tools"))
import build  # noqa: E402

RAM, PORTS = 0x20000000, 0x50000000
CYCLES_PER_MINUTE = 600
HIGH, LOW = 950, 50
COUNT_1, SET_1, SET_13 = 80, 200, 212
CONFIG_1, CONFIG_TAMPER, CONFIG_HEARTBEAT = 30, 45, 49
START = 0x0123456789ABCDEF


def build_image():
    tools = build.find_toolchain(None)
    includes = sorted({path.parent for folder in ("Core", "Drivers", "Middlewares")
                       for path in (build.APP / folder).rglob("*.h")} | {build.APP / "Core/Inc"})
    source = build.APP / "Core/Src"
    build.BUILD.mkdir(exist_ok=True)
    objects = build.compile_all(tools / "arm-none-eabi-gcc", [
        FIRMWARE / "tests/counters.c", source / "sensors/adc/home_adc.c", source / "config/home_config.c",
        source / "eeprom/eeprom.c"], includes, "-Os", build.BUILD / "test-counters")
    return build.link(tools, objects, build.APP / "slot.ld", "test-counters",
                      ["-nostartfiles", "--specs=nosys.specs", "--specs=nano.specs",
                       f"-Wl,--defsym=__slot_origin__={build.SLOTS['a']:#x}"])


class Board:
    """Input 1 is a counter. The clock counts the measuring cycles of the inputs, 10 in a second."""

    def __init__(self, image, pulses=(), sets=None, fails=lambda cycle, access: False):
        self.image = image
        self.memory = bytearray(256)
        self.memory[build.read_define("ADDRESS_DEVICE_ID_PART_0")] = 5
        self.memory[build.read_define("ADDRESS_ALARM_1")] = 3
        self.write_counter(1, START)
        self.inputs = {cycle + step for cycle in pulses for step in range(3)}
        self.sets = sets or {}
        self.fails = fails
        self.cycle = self.accesses = self.pointer = 0
        self.outgoing, self.message = b"", b""
        self.published = []
        self.config = None
        self.restarted = False

    def counter_address(self, number):
        return build.read_define(f"ADDRESS_COUNTER_{number}")

    def write_counter(self, number, value):
        address = self.counter_address(number)
        self.memory[address:address + 8] = struct.pack(">Q", value)

    def counter(self, number):
        address = self.counter_address(number)
        return struct.unpack(">Q", self.memory[address:address + 8])[0]

    def run(self, cycles):
        self.end = cycles
        uc = Uc(UC_ARCH_ARM, UC_MODE_THUMB | UC_MODE_MCLASS)
        uc.ctl_set_cpu_model(UC_CPU_ARM_CORTEX_M3)
        uc.mem_map(0x08000000, 64 * 1024)
        uc.mem_write(build.SLOTS["a"], self.image)
        uc.mem_map(RAM, 20 * 1024)
        uc.mem_map(PORTS, 0x1000)
        uc.hook_add(UC_HOOK_MEM_READ, self.on_read, begin=PORTS, end=PORTS + 0xFFF)
        uc.hook_add(UC_HOOK_MEM_WRITE, self.on_write, begin=PORTS, end=PORTS + 0xFFF)
        stack, reset = struct.unpack("<II", self.image[:8])
        uc.reg_write(UC_ARM_REG_MSP, stack)
        uc.reg_write(UC_ARM_REG_SP, stack)
        uc.emu_start(reset | 1, 0xFFFFFFFF)
        return self

    def access(self):
        self.accesses += 1
        return not self.fails(self.cycle, self.accesses)

    def on_read(self, uc, access, address, size, value, _):
        port = address - PORTS
        if port == 0x0C:
            answer = LOW if self.cycle in self.inputs else HIGH
        elif port == 0x10:
            answer = self.sets.get(self.cycle, (0, 0))[0]
        elif port == 0x14:
            answer = self.sets[self.cycle][1]
        elif port == 0x20:
            data, self.outgoing = self.outgoing, b""
            answer = 0 if self.access() else 1
            if answer == 0:
                self.pointer = struct.unpack(">H", data[:2])[0]
                for byte in data[2:]:
                    self.memory[self.pointer] = byte
                    self.pointer += 1
        elif port == 0x24:
            answer = self.memory[self.pointer] if self.access() else 0x100
        else:
            raise AssertionError(f"unexpected read of {address:#x}")
        uc.mem_write(address, struct.pack("<I", answer))

    def on_write(self, uc, access, address, size, value, _):
        port = address - PORTS
        if port == 0x00:
            self.config = value, self.device_id
        elif port == 0x04:
            self.device_id = value
        elif port == 0x08:
            self.cycle += 1
            if self.cycle >= self.end:
                uc.emu_stop()
        elif port == 0x1C:
            self.outgoing += bytes([value & 0xFF])
        elif port == 0x28:
            self.message += bytes([value & 0xFF])
        elif port == 0x2C:
            if value == COUNT_1:
                self.published.append(struct.unpack(">Q", self.message)[0])
            self.message = b""
        elif port == 0x30:
            self.restarted = True
            uc.emu_stop()


class CounterTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.image = build_image()

    def test_saves_and_sends_the_pulses_every_minute(self):
        board = Board(self.image, pulses=(100, 200, 700)).run(2 * CYCLES_PER_MINUTE + 50)
        self.assertEqual(board.published, [START + 2, START + 3])
        self.assertEqual(board.counter(1), START + 3)

    def test_repeats_a_failed_memory_access(self):
        board = Board(self.image, pulses=(100, 200, 700),
                      fails=lambda cycle, access: access % 3 == 0).run(2 * CYCLES_PER_MINUTE + 50)
        self.assertEqual(board.config, (0, 5))
        self.assertEqual(board.published, [START + 2, START + 3])
        self.assertEqual(board.counter(1), START + 3)

    def test_keeps_the_pulses_while_the_memory_does_not_answer(self):
        board = Board(self.image, pulses=(100, 200, 700),
                      fails=lambda cycle, access: 500 < cycle < 700).run(2 * CYCLES_PER_MINUTE + 50)
        self.assertEqual(board.published, [START + 3])
        self.assertEqual(board.counter(1), START + 3)

    def test_a_new_value_replaces_the_pulses_before_it(self):
        board = Board(self.image, pulses=(100, 200, 400), sets={300: (SET_1, 1000)}).run(CYCLES_PER_MINUTE + 50)
        self.assertEqual(board.published, [1001])
        self.assertEqual(board.counter(1), 1001)

    def test_sets_only_the_requested_counter(self):
        board = Board(self.image, sets={300: (SET_13, 1300), 301: (SET_13 + 1, 1400)}).run(400)
        self.assertEqual([board.counter(number) for number in range(1, 16)], [START] + [0] * 11 + [1300, 1400, 0])

    def test_does_not_restart_for_unchanged_settings(self):
        topics = [*range(CONFIG_1, CONFIG_1 + 15), CONFIG_TAMPER, CONFIG_HEARTBEAT]
        sets = {300 + i: (topic, 3 if topic == CONFIG_1 else 0) for i, topic in enumerate(topics)}
        board = Board(self.image, pulses=(100, 400), sets=sets).run(CYCLES_PER_MINUTE + 50)
        self.assertFalse(board.restarted)
        self.assertEqual(board.published, [START + 2])

    def test_saves_a_changed_setting_and_restarts(self):
        for topic, name in ((CONFIG_1, "ALARM_1"), (CONFIG_1 + 14, "ALARM_15"), (CONFIG_TAMPER, "TAMPER"),
                            (CONFIG_HEARTBEAT, "HEARTBEAT")):
            with self.subTest(name):
                board = Board(self.image, sets={300: (topic, 1)}).run(400)
                self.assertTrue(board.restarted)
                self.assertEqual(board.memory[build.read_define(f"ADDRESS_{name}")], 1)

    def test_reports_that_the_settings_cannot_be_read(self):
        board = Board(self.image, fails=lambda cycle, access: cycle == 0).run(10)
        self.assertNotEqual(board.config[0], 0)


if __name__ == "__main__":
    unittest.main()
