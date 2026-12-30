import paho.mqtt.client as mqtt
import logging
import mqtt_topics
import ssl
import time

MIN_CONNECT_DELAY = 1
MAX_CONNECT_DELAY = 60


class MqttManager:
    def __init__(self, host, port, username, password, deviceName, baseTopic):
        self.client = mqtt.Client(mqtt.CallbackAPIVersion.VERSION1)
        self.connectListeners = []
        self.baseTopic = baseTopic
        self.deviceName = deviceName

        context = ssl.create_default_context()

        logging.info("init mqtt...")
        self.client.on_connect = self.on_connect
        self.client.on_disconnect = self.on_disconnect
        self.client.username_pw_set(username, password)
        self.client.tls_set_context(context=context)
        self.client.will_set(self.getStatusTopic(), 'offline', retain=True)
        self.connect(host, int(port))

    def connect(self, host, port):
        # loop_forever only reconnects after a first successful connection
        delay = MIN_CONNECT_DELAY
        while True:
            try:
                self.client.connect(host, port, 20)
                return
            except OSError as e:
                logging.warning("Cannot connect to the broker, retrying in " +
                                str(delay) + " seconds: " + str(e))
                time.sleep(delay)
                delay = min(delay * 2, MAX_CONNECT_DELAY)

    def addConnectListener(self, listener):
        # Messages published while offline are lost, so anything that is not
        # published regularly has to be sent again after every connection.
        self.connectListeners.append(listener)

    def publish(self, topic, message, qos=0, retain=False):
        logging.debug("publish" + message)
        self.client.publish(topic, message, qos, retain)

    def publishWithBaseTopic(self, topic, message, qos=0, retain=False):
        logging.debug("publish" + message)
        self.publish(self.getTopicWithBase(topic), message, qos, retain)

    def publishIpAddress(self):
        self.publishWithBaseTopic(mqtt_topics.rpiIpAddressTopic,
                                  self.client.socket().getsockname()[0], retain=True)

    def getTopicWithBase(self, topic):
        return self.baseTopic + self.deviceName + '/resource-monitor/' + topic

    def getStatusTopic(self):
        return self.getTopicWithBase(mqtt_topics.statusTopic)

    def on_connect(self, mqtt_client, userdata, flags, rc):
        if rc != 0:
            logging.error("Broker refused the connection: " +
                          mqtt.connack_string(rc))
            return

        logging.info("Connected with result code " + str(rc))
        self.publish(self.getStatusTopic(), 'online', retain=True)
        for listener in self.connectListeners:
            listener()

    def on_disconnect(self, mqtt_client, userdata, rc):
        logging.warning("Disconnected with result code " + str(rc))

    def loop(self):
        self.client.loop_forever()
