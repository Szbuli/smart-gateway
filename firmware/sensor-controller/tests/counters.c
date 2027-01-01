/*
 * Runs the real home_adc.c, home_config.c and eeprom.c for test_counters.py. The memory chip
 * and the inputs are simulated by the test, through a few made-up registers.
 */

#include "adc.h"
#include "i2c.h"
#include "tim.h"
#include "can_support.h"
#include "eeprom.h"
#include "home_adc.h"
#include "home_config.h"

#define OTHER_ADDRESS 200

#define PORT(offset) (*(volatile uint32_t*) (0x50000000U + (offset)))
#define PORT_CONFIG_STATUS PORT(0x00)
#define PORT_DEVICE_ID PORT(0x04)
#define PORT_CYCLE PORT(0x08)
#define PORT_INPUT PORT(0x0C)
#define PORT_SET_TOPIC PORT(0x10)
#define PORT_SET_VALUE PORT(0x14)
#define PORT_I2C_BYTE PORT(0x1C)
#define PORT_I2C_WRITE PORT(0x20)
#define PORT_I2C_READ PORT(0x24)
#define PORT_SENT_BYTE PORT(0x28)
#define PORT_SENT_TOPIC PORT(0x2C)
#define PORT_RESTART PORT(0x30)

extern uint32_t _estack, _sidata, _sdata, _edata, _sbss, _ebss;
void Reset_Handler(void);

__attribute__((section(".isr_vector"), used))
static const uintptr_t vectors[] = { (uintptr_t) &_estack, (uintptr_t) Reset_Handler };

ADC_HandleTypeDef hadc1;
I2C_HandleTypeDef hi2c1;
TIM_HandleTypeDef htim3;

HAL_StatusTypeDef HAL_I2C_Master_Transmit(I2C_HandleTypeDef *handle, uint16_t device, uint8_t *data, uint16_t size,
		uint32_t timeout) {
	for (uint16_t i = 0; i < size; i++) {
		PORT_I2C_BYTE = data[i];
	}
	return PORT_I2C_WRITE;
}

HAL_StatusTypeDef HAL_I2C_Master_Receive(I2C_HandleTypeDef *handle, uint16_t device, uint8_t *data, uint16_t size,
		uint32_t timeout) {
	uint32_t answer = PORT_I2C_READ;
	if (answer > 0xFF) {
		return HAL_ERROR;
	}
	*data = answer;
	return HAL_OK;
}

static uint32_t otherStack[256];
static uint32_t *otherStackPointer;

/* Every delay switches between processAdc() and a second task, which also uses the memory */
__attribute__((naked)) static void switchTask(uint32_t **stackPointer __attribute__((unused))) {
	__asm volatile("push {r4-r11, lr}\n mov r1, sp\n ldr r2, [r0]\n mov sp, r2\n str r1, [r0]\n pop {r4-r11, pc}\n");
}

osStatus osDelay(uint32_t milliseconds) {
	switchTask(&otherStackPointer);
	return osOK;
}

static void otherTask(void) {
	for (uint8_t i = 0;; i++) {
		writeByteEEPROM(OTHER_ADDRESS, i);
		osDelay(1);
	}
}

void vPortEnterCritical(void) {
}

void vPortExitCritical(void) {
}

void vTaskSuspend(TaskHandle_t task) {
}

void home_error(uint16_t errorCode) {
}

void HAL_NVIC_SystemReset(void) {
	PORT_RESTART = 1;
	for (;;) {
	}
}

void putCanMessageToQueue(uint32_t topic, uint8_t *data, uint8_t length, uint8_t RTR) {
	for (uint8_t i = 0; i < length; i++) {
		PORT_SENT_BYTE = data[i];
	}
	PORT_SENT_TOPIC = topic;
}

uint32_t ulTaskNotifyTake(BaseType_t clear, TickType_t ticks) {
	PORT_CYCLE = 1;
	rawAdcData[0] = 1000;
	rawAdcData[1] = PORT_INPUT;
	uint32_t topic = PORT_SET_TOPIC;
	if (topic >= ALARM_CONTROLLER_CONFIGURE_SENSOR_1 && topic <= ALARM_CONTROLLER_CONFIGURE_SENSOR_15) {
		configureSensor(topic, PORT_SET_VALUE);
	} else if (topic == ALARM_CONTROLLER_CONFIGURE_TAMPER) {
		configureTamper(PORT_SET_VALUE);
	} else if (topic == ALARM_CONTROLLER_CONFIGURE_HEARTBEAT) {
		configureHeartbeat(PORT_SET_VALUE);
	} else if (topic != 0) {
		configureCounterCurrentValue(topic, PORT_SET_VALUE);
	}
	return 1;
}

void Reset_Handler(void) {
	uint32_t *source = &_sidata;
	for (uint32_t *target = &_sdata; target < &_edata;) {
		*target++ = *source++;
	}
	for (uint32_t *target = &_sbss; target < &_ebss;) {
		*target++ = 0;
	}
	otherStackPointer = &otherStack[sizeof(otherStack) / 4 - 9];
	otherStackPointer[8] = (uint32_t) (uintptr_t) otherTask;
	HAL_StatusTypeDef status = readConfigOnStartup();
	PORT_DEVICE_ID = homeConfig.deviceId;
	PORT_CONFIG_STATUS = status;
	processAdc();
}
