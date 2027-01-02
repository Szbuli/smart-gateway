/*
 * relay.c
 *
 *  Created on: 2020.05.13.
 *      Author: Szbuli
 */

#include "relay.h"
#include "can_support.h"
#include "eeprom.h"
#include "gpio.h"
#include "home_config.h"

#define REPORT_INTERVAL_SECONDS 60
#define EMPTY_EEPROM 0xFFFF

#define ADDRESS_AUTO_OFF(relay) (ADDRESS_RELAYS + (relay) * RELAY_SETTINGS_SIZE)
#define ADDRESS_POWER_OUTAGE_MEMORY(relay) (ADDRESS_AUTO_OFF(relay) + 2)
#define ADDRESS_SAVED_STATE(relay) (ADDRESS_AUTO_OFF(relay) + 3)

typedef struct {
	uint32_t onSince;
	uint16_t autoOffSeconds;
	uint8_t on;
	uint8_t powerOutageMemory;
	uint8_t savedState;
} Relay;

static const uint16_t pins[RELAY_COUNT] = { RELAY_1_Pin, RELAY_2_Pin, RELAY_3_Pin, RELAY_4_Pin, RELAY_5_Pin };
static Relay relays[RELAY_COUNT];
static volatile uint8_t secondsToReport;

static void setRelay(uint8_t relay, uint8_t on) {
	relays[relay].on = on;
	relays[relay].onSince = HAL_GetTick();
	HAL_GPIO_WritePin(RELAY_1_GPIO_Port, pins[relay], on ? GPIO_PIN_SET : GPIO_PIN_RESET);
}

static void reportRelay(uint8_t relay) {
	putCanMessageToQueue(RELAY_CONTROLLER_RELAY_1_STATE + relay, &relays[relay].on, 1, CAN_RTR_DATA);
}

HAL_StatusTypeDef startRelays(void) {
	for (uint8_t i = 0; i < RELAY_COUNT; i++) {
		uint8_t high, low, powerOutageMemory, savedState;
		if (readByteEEPROM(ADDRESS_AUTO_OFF(i), &high) != HAL_OK || readByteEEPROM(ADDRESS_AUTO_OFF(i) + 1, &low) != HAL_OK
				|| readByteEEPROM(ADDRESS_POWER_OUTAGE_MEMORY(i), &powerOutageMemory) != HAL_OK
				|| readByteEEPROM(ADDRESS_SAVED_STATE(i), &savedState) != HAL_OK) {
			return HAL_ERROR;
		}
		uint16_t autoOffSeconds = high << 8 | low;
		relays[i].autoOffSeconds = autoOffSeconds == EMPTY_EEPROM ? 0 : autoOffSeconds;
		relays[i].powerOutageMemory = powerOutageMemory == 1;
		relays[i].savedState = savedState;
	}
	for (uint8_t i = 0; i < RELAY_COUNT; i++) {
		if (relays[i].powerOutageMemory && relays[i].savedState == 1) {
			setRelay(i, 1);
		}
	}
	return HAL_OK;
}

static void configureAutoOff(uint8_t relay, uint16_t seconds) {
	if (seconds == EMPTY_EEPROM) {
		seconds--;
	}
	if (relays[relay].autoOffSeconds != seconds) {
		relays[relay].autoOffSeconds = seconds;
		writeByteEEPROM(ADDRESS_AUTO_OFF(relay), seconds >> 8);
		writeByteEEPROM(ADDRESS_AUTO_OFF(relay) + 1, seconds);
	}
}

static void configurePowerOutageMemory(uint8_t relay, uint8_t on) {
	if (relays[relay].powerOutageMemory != on) {
		relays[relay].powerOutageMemory = on;
		writeByteEEPROM(ADDRESS_POWER_OUTAGE_MEMORY(relay), on);
	}
}

static uint8_t isForRelay(uint16_t topicId, uint16_t firstTopicId) {
	return topicId >= firstTopicId && topicId < firstTopicId + RELAY_COUNT;
}

void handleRelayMessage(uint16_t topicId, const uint8_t *data, uint8_t length) {
	if (isForRelay(topicId, RELAY_CONTROLLER_SET_RELAY_1) && length >= 1) {
		uint8_t relay = topicId - RELAY_CONTROLLER_SET_RELAY_1;
		setRelay(relay, data[0] != 0);
		reportRelay(relay);
	} else if (isForRelay(topicId, RELAY_CONTROLLER_RELAY_1_AUTO_OFF) && length >= 2) {
		configureAutoOff(topicId - RELAY_CONTROLLER_RELAY_1_AUTO_OFF, data[0] << 8 | data[1]);
	} else if (isForRelay(topicId, RELAY_CONTROLLER_RELAY_1_POWER_OUTAGE_MEMORY) && length >= 1) {
		configurePowerOutageMemory(topicId - RELAY_CONTROLLER_RELAY_1_POWER_OUTAGE_MEMORY, data[0] != 0);
	}
}

void saveRelayStates(void) {
	for (uint8_t i = 0; i < RELAY_COUNT; i++) {
		uint8_t on = relays[i].on;
		if (relays[i].powerOutageMemory && relays[i].savedState != on
				&& writeByteEEPROM(ADDRESS_SAVED_STATE(i), on) == HAL_OK) {
			relays[i].savedState = on;
		}
	}
}

void checkRelays(void) {
	if (!homeConfig.deviceLoaded) {
		return;
	}
	// a command that arrives in between would be switched off or reported wrongly
	vTaskSuspendAll();
	uint8_t reportAll = secondsToReport == 0;
	for (uint8_t i = 0; i < RELAY_COUNT; i++) {
		uint8_t expired = relays[i].on && relays[i].autoOffSeconds != 0
				&& HAL_GetTick() - relays[i].onSince >= relays[i].autoOffSeconds * 1000U;
		if (expired) {
			setRelay(i, 0);
		}
		if (expired || reportAll) {
			reportRelay(i);
		}
	}
	secondsToReport = reportAll ? REPORT_INTERVAL_SECONDS - 1 : secondsToReport - 1;
	xTaskResumeAll();
}

void requestRelayReport(void) {
	secondsToReport = 0;
}
