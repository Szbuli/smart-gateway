/*
 * eeprom.c
 *
 *  Created on: 2017.03.31.
 *      Author: Szbuli
 */

#include "eeprom.h"
#include "i2c.h"

#define ATTEMPTS 3

static volatile uint8_t locked;

// a FreeRTOS mutex would need 1.2 KB more flash
static void lock() {
	for (;;) {
		taskENTER_CRITICAL();
		uint8_t wasLocked = locked;
		locked = 1;
		taskEXIT_CRITICAL();
		if (!wasLocked) {
			return;
		}
		osDelay(1);
	}
}

static void unlock() {
	locked = 0;
}

void pingEEPROM() {
	uint8_t buffer = 0;
	HAL_I2C_Master_Transmit(&EEPROM_I2C, ((uint16_t) EEPROM_I2C_ADDRESS << 1), &buffer, 1, (uint32_t) 100);
}

HAL_StatusTypeDef readByteEEPROM(uint16_t address, uint8_t *data) {
	assert_param(address < 8192);

	uint8_t buffer[2] = { (address >> 8) & 0xFF, address & 0xFF };
	HAL_StatusTypeDef status = HAL_ERROR;
	for (uint8_t i = 0; i < ATTEMPTS && status != HAL_OK; i++) {
		lock();
		status = HAL_I2C_Master_Transmit(&EEPROM_I2C, ((uint16_t) EEPROM_I2C_ADDRESS << 1), buffer, 2, (uint32_t) 100);
		osDelay(10);
		if (status == HAL_OK) {
			status = HAL_I2C_Master_Receive(&EEPROM_I2C, ((uint16_t) EEPROM_I2C_ADDRESS << 1), data, 1, 100);
		}
		unlock();
	}
	return status;
}

HAL_StatusTypeDef writeByteEEPROM(uint16_t address, uint8_t data) {
	assert_param(address < 8192);

	uint8_t buffer[3] = { (address >> 8) & 0xFF, address & 0xFF, data };
	HAL_StatusTypeDef status = HAL_ERROR;
	for (uint8_t i = 0; i < ATTEMPTS && status != HAL_OK; i++) {
		if (i > 0) {
			osDelay(10);
		}
		lock();
		status = HAL_I2C_Master_Transmit(&EEPROM_I2C, ((uint16_t) EEPROM_I2C_ADDRESS << 1), buffer, 3, (uint32_t) 100);
		unlock();
	}
	return status;
}

void writeProtectedByteEEPROM(uint16_t address, uint8_t data) {
	assert_param(address < 8192);

	if (address == 0) {
		return;
	}

	writeByteEEPROM(address, data);
}

HAL_StatusTypeDef read8ByteEEPROM(uint16_t address, uint64_t *data) {
	assert_param(address < 8192);

	uint64_t result = 0;
	for (uint8_t i = 0; i < 8; i++) {
		uint8_t byte;
		HAL_StatusTypeDef status = readByteEEPROM(address + i, &byte);
		if (status != HAL_OK) {
			return status;
		}
		result |= ((uint64_t) byte << (8 * (7 - i)));
	}
	*data = result;
	return HAL_OK;
}

HAL_StatusTypeDef write8ByteEEPROM(uint16_t address, uint64_t data) {
	assert_param(address < 8192);

	HAL_StatusTypeDef status = HAL_OK;
	for (uint8_t i = 0; i < 8; i++) {
		uint8_t byte = (data >> (8 * (7 - i))) & 0xFF;
		status = writeByteEEPROM(address + i, byte);
		if (status != HAL_OK) {
			return status;
		}
	}
	return status;
}
