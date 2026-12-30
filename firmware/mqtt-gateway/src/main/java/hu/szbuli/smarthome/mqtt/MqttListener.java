package hu.szbuli.smarthome.mqtt;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import com.hivemq.client.mqtt.mqtt5.Mqtt5AsyncClient;
import com.hivemq.client.mqtt.mqtt5.message.subscribe.Mqtt5RetainHandling;
import com.hivemq.client.mqtt.mqtt5.message.subscribe.Mqtt5Subscribe;
import hu.szbuli.smarthome.gateway.stat.MessageStats;
import hu.szbuli.smarthome.rpi.mqtt.proxy.Gateway;

public class MqttListener {

  private static final Logger logger = LoggerFactory.getLogger(MqttListener.class);

  private String originalTopic;
  private Gateway gateway;
  private Mqtt5AsyncClient mqttClient;
  private MessageStats messageStats;

  public MqttListener(Mqtt5AsyncClient mqttClient, Gateway gateway, String originalTopic,
      MessageStats messageStats) {
    super();
    this.mqttClient = mqttClient;
    this.originalTopic = originalTopic;
    this.gateway = gateway;
    this.messageStats = messageStats;
  }

  public void subscribe(String topic) {
    logger.debug("subscribing to topic: {}", topic);
    Mqtt5Subscribe subscribe = Mqtt5Subscribe.builder()
        .topicFilter(topic)
        .noLocal(true)
        .retainHandling(Mqtt5RetainHandling.DO_NOT_SEND)
        .build();
    mqttClient.subscribe(subscribe, publish -> {
      try {
        this.gateway.processIncomingMqttMessage(publish, originalTopic);
      } catch (Exception e) {
        logger.error("mqtt receive error", e);
        this.messageStats.mqttError();
      }
    });
  }

}
