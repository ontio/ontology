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

package ledgerstore

import (
	"fmt"
	"math"
	"strconv"
	"sync"
	"testing"

	"github.com/ontio/ontology/common/config"
	coreutils "github.com/ontio/ontology/core/utils"
)

func TestTuneGasFeeByHeightZeroRound(t *testing.T) {
	if got := tuneGasFeeByHeight(math.MaxUint32, 42, 0, 100); got != 42 {
		t.Fatalf("zero gas round returned %d, want original gas", got)
	}
}

func TestSystemTransactionDetectionByHeight(t *testing.T) {
	oldNetwork := config.DefConfig.P2PNode.NetworkId
	config.DefConfig.P2PNode.NetworkId = config.NETWORK_ID_MAIN_NET
	t.Cleanup(func() {
		config.DefConfig.P2PNode.NetworkId = oldNetwork
	})
	activationHeight := config.GetExecutionAuditFixHeight()

	systemTx := coreutils.CreateGovernaceTransaction(activationHeight)
	if !isSystemTransaction(systemTx, activationHeight) {
		t.Fatal("genuine governance transaction was not recognized")
	}
	mutable := systemTx.IntoMutable()
	mutable.Nonce++
	malicious, err := mutable.IntoImmutable()
	if err != nil {
		t.Fatal(err)
	}
	if isSystemTransaction(malicious, activationHeight) {
		t.Fatal("user transaction reusing governance bytecode was treated as system")
	}
	if !isSystemTransaction(malicious, activationHeight-1) {
		t.Fatal("legacy height behavior changed")
	}
}

func TestSyncMapRange(t *testing.T) {
	m := sync.Map{}

	for i := 0; i < 10; i++ {
		m.Store("k"+strconv.Itoa(i), "v"+strconv.Itoa(i))
	}
	cnt := 0

	m.Range(func(key, value interface{}) bool {
		fmt.Printf("key :%s, val :%s\n", key, value)

		if key == "k5" {
			return false
		}
		cnt += 1
		return true
	})

	fmt.Println(cnt)

}

//panic
//func TestMapRange(t *testing.T) {
//	m := make(map[string]int)
//
//	m["key"] = 10
//
//	for i := 0; i < 1000; i++ {
//		go add(m, i)
//	}
//
//}

func add(m map[string]int, va int) {
	m["key"] = va
}

func TestSyncMapRW(t *testing.T) {
	m := &sync.Map{}
	m.Store("key", 10)
	for i := 0; i < 100000; i++ {
		go addsync(m, i)
	}

}

func addsync(m *sync.Map, va int) {
	m.Store("key", va)
}
