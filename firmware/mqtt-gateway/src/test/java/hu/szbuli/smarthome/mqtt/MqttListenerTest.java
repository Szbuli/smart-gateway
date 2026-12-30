package hu.szbuli.smarthome.mqtt;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;
import static org.mockito.Mockito.mock;
import static org.mockito.Mockito.verify;

import java.util.function.Consumer;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.mockito.ArgumentCaptor;

import com.hivemq.client.mqtt.mqtt5.Mqtt5AsyncClient;
import com.hivemq.client.mqtt.mqtt5.message.publish.Mqtt5Publish;
import com.hivemq.client.mqtt.mqtt5.message.subscribe.Mqtt5RetainHandling;
import com.hivemq.client.mqtt.mqtt5.message.subscribe.Mqtt5Subscribe;
import com.hivemq.client.mqtt.mqtt5.message.subscribe.Mqtt5Subscription;
import hu.szbuli.smarthome.gateway.stat.MessageStats;
import hu.szbuli.smarthome.rpi.mqtt.proxy.Gateway;

public class MqttListenerTest {

  private static final String CONFIG_TOPIC = "a/${deviceId}/set_count";

  private Gateway gateway;
  private Mqtt5Subscription subscription;
  private Consumer<Mqtt5Publish> callback;

  @BeforeEach
  @SuppressWarnings("unchecked")
  void subscribe() {
    Mqtt5AsyncClient client = mock(Mqtt5AsyncClient.class);
    gateway = mock(Gateway.class);
    new MqttListener(client, gateway, CONFIG_TOPIC, mock(MessageStats.class))
        .subscribe("a/+/set_count");

    ArgumentCaptor<Mqtt5Subscribe> subscribeCaptor = ArgumentCaptor.forClass(Mqtt5Subscribe.class);
    ArgumentCaptor<Consumer<Mqtt5Publish>> callbackCaptor = ArgumentCaptor.forClass(Consumer.class);
    verify(client).subscribe(subscribeCaptor.capture(), callbackCaptor.capture());
    subscription = subscribeCaptor.getValue().getSubscriptions().get(0);
    callback = callbackCaptor.getValue();
  }

  @Test
  void retainedMessagesAreNotRequested() {
    assertEquals(Mqtt5RetainHandling.DO_NOT_SEND, subscription.getRetainHandling());
  }

  @Test
  void ownMessagesAreNotReceived() {
    assertTrue(subscription.isNoLocal());
  }

  @Test
  void newMessagesReachTheGateway() {
    Mqtt5Publish message = Mqtt5Publish.builder().topic("a/101/set_count").payload("5".getBytes()).build();
    callback.accept(message);
    verify(gateway).processIncomingMqttMessage(message, CONFIG_TOPIC);
  }

}
