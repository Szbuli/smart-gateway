/*
 * relay.h
 *
 *  Created on: 2020.05.13.
 *      Author: Szbuli
 */

#ifndef RELAY_RELAY_H_
#define RELAY_RELAY_H_

#include "cmsis_os.h"
#include "stm32f1xx_hal.h"

HAL_StatusTypeDef startRelays(void);
void handleRelayMessage(uint16_t topicId, const uint8_t *data, uint8_t length);
void saveRelayStates(void);
void checkRelays(void);
void requestRelayReport(void);

#endif /* RELAY_RELAY_H_ */
