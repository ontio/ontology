/*
 * Copyright (C) 2018 The ontology Authors
 * This file is part of The ontology library.
 *
 * The ontology is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Lesser General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * The ontology is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU Lesser General Public License for more details.
 *
 * You should have received a copy of the GNU Lesser General Public License
 * along with The ontology.  If not, see <http://www.gnu.org/licenses/>.
 */

package smartcontract

import (
	"testing"

	"github.com/ontio/ontology/common/config"
	"github.com/ontio/ontology/smartcontract/event"
)

func TestPushNotificationsEnforcesTransactionBudget(t *testing.T) {
	oldNetwork := config.DefConfig.P2PNode.NetworkId
	config.DefConfig.P2PNode.NetworkId = config.NETWORK_ID_MAIN_NET
	t.Cleanup(func() {
		config.DefConfig.P2PNode.NetworkId = oldNetwork
	})
	contract := &SmartContract{Config: &Config{Height: config.GetExecutionAuditFixHeight()}}
	notifications := make([]*event.NotifyEventInfo, MAX_NOTIFICATIONS+1)
	if err := contract.PushNotifications(notifications); err == nil {
		t.Fatal("notification count limit was not enforced")
	}

	contract = &SmartContract{Config: &Config{Height: config.GetExecutionAuditFixHeight()}}
	notification := &event.NotifyEventInfo{Size: MAX_NOTIFY_BYTES + 1}
	if err := contract.PushNotifications([]*event.NotifyEventInfo{notification}); err == nil {
		t.Fatal("notification byte limit was not enforced")
	}
}
