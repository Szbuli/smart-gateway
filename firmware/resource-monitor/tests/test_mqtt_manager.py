import os
import sys
import unittest
from unittest.mock import MagicMock, call, patch

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'src'))

import mqtt_manager  # noqa: E402

STATUS_TOPIC = 'base/dev/resource-monitor/status'


class MqttManagerTest(unittest.TestCase):
    def setUp(self):
        clientPatch = patch('mqtt_manager.mqtt.Client')
        sleepPatch = patch('mqtt_manager.time.sleep')
        self.client = clientPatch.start().return_value
        self.sleep = sleepPatch.start()
        self.addCleanup(patch.stopall)

    def createManager(self):
        return mqtt_manager.MqttManager(
            'host', '8883', 'user', 'password', 'dev', 'base/')

    def test_retries_until_the_broker_is_available(self):
        self.client.connect.side_effect = [
            ConnectionRefusedError(), OSError(), None]
        with self.assertLogs(level='WARNING'):
            self.createManager()
        self.assertEqual(3, self.client.connect.call_count)
        self.assertEqual([call(1), call(2)], self.sleep.call_args_list)

    def test_retry_delay_is_limited(self):
        self.client.connect.side_effect = [OSError()] * 10 + [None]
        with self.assertLogs(level='WARNING'):
            self.createManager()
        self.assertEqual(call(60), self.sleep.call_args)

    def test_every_connection_publishes_status_and_calls_listeners(self):
        manager = self.createManager()
        listener = MagicMock()
        manager.addConnectListener(listener)
        manager.on_connect(self.client, None, {}, 0)
        manager.on_connect(self.client, None, {}, 0)
        self.assertEqual(2, listener.call_count)
        self.client.publish.assert_called_with(
            STATUS_TOPIC, 'online', 0, True)

    def test_ip_address_is_the_local_end_of_the_broker_connection(self):
        manager = self.createManager()
        self.client.socket.return_value.getsockname.return_value = (
            '192.0.2.10', 50000)
        manager.publishIpAddress()
        self.client.publish.assert_called_with(
            'base/dev/resource-monitor/ip', '192.0.2.10', 0, True)

    def test_refused_connection_publishes_nothing(self):
        manager = self.createManager()
        listener = MagicMock()
        manager.addConnectListener(listener)
        with self.assertLogs(level='ERROR'):
            manager.on_connect(self.client, None, {}, 5)
        listener.assert_not_called()
        self.client.publish.assert_not_called()

    def test_disconnect_callback_accepts_the_paho_arguments(self):
        manager = self.createManager()
        with self.assertLogs(level='WARNING'):
            self.client.on_disconnect(self.client, None, 16)


if __name__ == '__main__':
    unittest.main()
