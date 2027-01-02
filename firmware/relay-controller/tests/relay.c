/*
 * Runs the real relay.c, and the real code that receives, stores and sends its messages, for
 * test_relay.py. The messages, the clock, the EEPROM and the pins are simulated by the test,
 * through a few made-up registers.
 */

#include "can_support.h"
#include "gpio.h"
#include "home_config.h"
#include "i2c.h"
#include "ota/ota.h"
#include "relay.h"

#define PORT(offset) (*(volatile uint32_t*) (0x50000000U + (offset)))
#define PORT_EEPROM_FAILS PORT(0x00)
#define PORT_EEPROM_ADDRESS PORT(0x04)
#define PORT_EEPROM_DATA PORT(0x08)
#define PORT_RESTART PORT(0x0C)
#define PORT_START_FAILED PORT(0x10)
#define PORT_EVENT PORT(0x14)
#define PORT_MESSAGE_TOPIC PORT(0x18)
#define PORT_MESSAGE_LENGTH PORT(0x1C)
#define PORT_MESSAGE_DATA PORT(0x20)
#define PORT_CLOCK PORT(0x24)
#define PORT_SUSPENDED PORT(0x28)
#define PORT_PIN PORT(0x2C)
#define PORT_SENT_VALUE PORT(0x30)
#define PORT_SENT_TOPIC PORT(0x34)

enum { EVENT_TIMEOUT, EVENT_MESSAGE, EVENT_CHECK, EVENT_BUS_RECOVERED };

extern uint32_t _estack, _sbss, _ebss;
extern osMessageQId canReceiveQueueHandle;
void Reset_Handler(void);

__attribute__((section(".isr_vector"), used))
static const uintptr_t vectors[] = { (uintptr_t) &_estack, (uintptr_t) Reset_Handler };

I2C_HandleTypeDef hi2c1;
CAN_HandleTypeDef hcan;

HAL_StatusTypeDef HAL_I2C_Master_Transmit(I2C_HandleTypeDef *handle, uint16_t device, uint8_t *data, uint16_t size,
		uint32_t timeout) {
	if (PORT_EEPROM_FAILS) {
		return HAL_ERROR;
	}
	PORT_EEPROM_ADDRESS = data[0] << 8 | data[1];
	if (size == 3) {
		PORT_EEPROM_DATA = data[2];
	}
	return HAL_OK;
}

HAL_StatusTypeDef HAL_I2C_Master_Receive(I2C_HandleTypeDef *handle, uint16_t device, uint8_t *data, uint16_t size,
		uint32_t timeout) {
	*data = PORT_EEPROM_DATA;
	return HAL_OK;
}

BaseType_t xQueueReceive(QueueHandle_t queue, void *buffer, TickType_t ticks) {
	for (;;) {
		uint32_t event = PORT_EVENT;
		if (event == EVENT_TIMEOUT) {
			return pdFALSE;
		} else if (event == EVENT_CHECK) {
			checkRelays();
		} else if (event == EVENT_BUS_RECOVERED) {
			requestRelayReport();
		} else {
			RECEIVED_CAN_OBJECT *message = buffer;
			uint32_t data = PORT_MESSAGE_DATA;
			*message = (RECEIVED_CAN_OBJECT) { .id = PORT_MESSAGE_TOPIC << 16 | homeConfig.deviceId, .DLC = PORT_MESSAGE_LENGTH,
					.data0 = data, .data1 = data >> 8, .data2 = data >> 16 };
			return pdTRUE;
		}
	}
}

BaseType_t xQueueGenericSend(QueueHandle_t queue, const void *item, TickType_t ticks, BaseType_t position) {
	const CAN_OBJECT *message = item;
	PORT_SENT_VALUE = message->data[0];
	PORT_SENT_TOPIC = message->topicId;
	return pdPASS;
}

void vTaskSuspendAll(void) {
	PORT_SUSPENDED = 1;
}

BaseType_t xTaskResumeAll(void) {
	PORT_SUSPENDED = 0;
	return pdFALSE;
}

uint32_t HAL_GetTick(void) {
	return PORT_CLOCK;
}

void HAL_GPIO_WritePin(GPIO_TypeDef *port, uint16_t pin, GPIO_PinState state) {
	if (port == RELAY_1_GPIO_Port) {
		PORT_PIN = pin | state << 16;
	}
}

osStatus osDelay(uint32_t milliseconds) {
	return osOK;
}

GPIO_PinState HAL_GPIO_ReadPin(GPIO_TypeDef *port, uint16_t pin) {
	return GPIO_PIN_SET;
}

void otaHandleMessage(uint16_t topicId, const uint8_t *data, uint8_t length) {
}

void vTaskDelete(TaskHandle_t task) {
	for (;;) {
	}
}

void assert_failed(uint8_t *file, uint32_t line) {
	PORT_START_FAILED = 1;
	for (;;) {
	}
}

void HAL_NVIC_SystemReset(void) {
	PORT_RESTART = 1;
	for (;;) {
	}
}

void Reset_Handler(void) {
	for (uint32_t *target = &_sbss; target < &_ebss;) {
		*target++ = 0;
	}
	checkRelays();
	if (readConfigOnStartup() != HAL_OK || startRelays() != HAL_OK) {
		PORT_START_FAILED = 1;
	}
	homeConfig.deviceLoaded = 1;
	canReceiveQueueHandle = (osMessageQId) 1;
	receiveCANMessageFromQueue();
}
