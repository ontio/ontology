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

package graphql

import (
	"math/big"
	"testing"

	gethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ontio/ontology/core/payload"
	"github.com/ontio/ontology/core/types"
)

func TestNewBlockRejectsMissingBlock(t *testing.T) {
	if _, err := NewBlock(nil); err == nil {
		t.Fatal("nil block must return an error")
	}
}

func TestNewTransactionSupportsEIP155(t *testing.T) {
	eipTx := gethtypes.NewTransaction(0, [20]byte{1}, big.NewInt(0), 21000, big.NewInt(1), nil)
	result, err := NewTransaction(&types.Transaction{
		Payload: &payload.EIP155Code{EIPTx: eipTx},
	}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if result.TxType != EIP155 || result.Payload.Code() == "" {
		t.Fatal("EIP155 transaction was not converted")
	}
}

func TestNewTransactionPanicsOnUnknownPayload(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("unknown transaction payload must panic")
		}
	}()
	_, _ = NewTransaction(&types.Transaction{}, 1)
}
