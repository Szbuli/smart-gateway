package hu.szbuli.smarthome.gateway.homeassistant;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;

import java.util.concurrent.ArrayBlockingQueue;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;

import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.hivemq.client.mqtt.mqtt5.Mqtt5Client;
import hu.szbuli.smarthome.can.CanMessage;
import hu.szbuli.smarthome.gateway.stat.MessageStats;
import hu.szbuli.smarthome.mqtt.MqttManager;
import hu.szbuli.smarthome.rpi.mqtt.proxy.Gateway;

public class NumberRetainTest {

  private static final String SENSOR = "smarthome/alarm_controller/101/sensor/1/";
  private static final String DISCOVERY = "homeassistant/number/alarm_controller_101/";

  private MqttManager mqttManager;
  private Gateway gateway;

  @BeforeEach
  void createGateway() throws Exception {
    mqttManager = mock(MqttManager.class);
    when(mqttManager.getMqttClient()).thenReturn(Mqtt5Client.builder().buildAsync());
    DiscoveryManager discoveryManager =
        new DiscoveryManager(mqttManager, new DeviceType[0], "gateway");
    gateway = new Gateway("config.csv", mqttManager, discoveryManager, null,
        new ArrayBlockingQueue<>(1), mock(MessageStats.class));
  }

  @Test
  void counterValueIsNotRetained() throws Exception {
    receive(200, 0, 0, 0, 0, 0, 0, 5, 220);
    verify(mqttManager).publishMqttMessage(eq(SENSOR + "set_count"), any(byte[].class), eq(false));

    receive(53, 1, 0, 0, 1, 0, 200, 0, 47);
    JsonNode number = discoveryMessage("counter_value_200/config");
    assertEquals(SENSOR + "set_count", number.get("command_topic").asText());
    assertEquals(false, number.get("retain").asBoolean());
  }

  @Test
  void sensorTypeIsRetained() throws Exception {
    receive(30, 3);
    verify(mqttManager).publishMqttMessage(eq(SENSOR + "config"), any(byte[].class), eq(true));

    receive(52, 1, 0, 0, 1, 0, 30, 0, 47);
    JsonNode number = discoveryMessage("sensor_type_30/config");
    assertEquals(SENSOR + "config", number.get("command_topic").asText());
    assertEquals(true, number.get("retain").asBoolean());
  }

  private void receive(int topicId, int... data) {
    byte[] bytes = new byte[data.length];
    for (int i = 0; i < data.length; i++) {
      bytes[i] = (byte) data[i];
    }
    CanMessage message = new CanMessage();
    message.setTopicId(topicId);
    message.setDeviceId(101);
    message.setData(bytes);
    gateway.processIncomingCanMessage(message);
  }

  private JsonNode discoveryMessage(String topic) throws Exception {
    ArgumentCaptor<String> payload = ArgumentCaptor.forClass(String.class);
    verify(mqttManager).publishMqttMessage(eq(DISCOVERY + topic), payload.capture(), eq(true));
    return new ObjectMapper().readTree(payload.getValue());
  }

}
