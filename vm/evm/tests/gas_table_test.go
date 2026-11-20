// Copyright (C) 2021 The Ontology Authors
// Copyright 2017 The go-ethereum Authors
// This file is part of the go-ethereum library.
//
// The go-ethereum library is free software: you can redistribute it and/or modify
// it under the terms of the GNU Lesser General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// The go-ethereum library is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Lesser General Public License for more details.
//
// You should have received a copy of the GNU Lesser General Public License
// along with the go-ethereum library. If not, see <http://www.gnu.org/licenses/>.

package tests

import (
	"math"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ontio/ontology/common/config"
	"github.com/ontio/ontology/core/store/leveldbstore"
	"github.com/ontio/ontology/core/store/overlaydb"
	"github.com/ontio/ontology/smartcontract/service/native/ong"
	"github.com/ontio/ontology/smartcontract/storage"
	"github.com/ontio/ontology/vm/evm"
	"github.com/ontio/ontology/vm/evm/errors"
	"github.com/ontio/ontology/vm/evm/params"
)

var eip2200Tests = []struct {
	original byte
	gaspool  uint64
	input    string
	used     uint64
	refund   uint64
	failure  error
}{
	{0, math.MaxUint64, "0x60006000556000600055", 1612, 0, nil},                // 0 -> 0 -> 0
	{0, math.MaxUint64, "0x60006000556001600055", 20812, 0, nil},               // 0 -> 0 -> 1
	{0, math.MaxUint64, "0x60016000556000600055", 20812, 19200, nil},           // 0 -> 1 -> 0
	{0, math.MaxUint64, "0x60016000556002600055", 20812, 0, nil},               // 0 -> 1 -> 2
	{0, math.MaxUint64, "0x60016000556001600055", 20812, 0, nil},               // 0 -> 1 -> 1
	{1, math.MaxUint64, "0x60006000556000600055", 5812, 15000, nil},            // 1 -> 0 -> 0
	{1, math.MaxUint64, "0x60006000556001600055", 5812, 4200, nil},             // 1 -> 0 -> 1
	{1, math.MaxUint64, "0x60006000556002600055", 5812, 0, nil},                // 1 -> 0 -> 2
	{1, math.MaxUint64, "0x60026000556000600055", 5812, 15000, nil},            // 1 -> 2 -> 0
	{1, math.MaxUint64, "0x60026000556003600055", 5812, 0, nil},                // 1 -> 2 -> 3
	{1, math.MaxUint64, "0x60026000556001600055", 5812, 4200, nil},             // 1 -> 2 -> 1
	{1, math.MaxUint64, "0x60026000556002600055", 5812, 0, nil},                // 1 -> 2 -> 2
	{1, math.MaxUint64, "0x60016000556000600055", 5812, 15000, nil},            // 1 -> 1 -> 0
	{1, math.MaxUint64, "0x60016000556002600055", 5812, 0, nil},                // 1 -> 1 -> 2
	{1, math.MaxUint64, "0x60016000556001600055", 1612, 0, nil},                // 1 -> 1 -> 1
	{0, math.MaxUint64, "0x600160005560006000556001600055", 40818, 19200, nil}, // 0 -> 1 -> 0 -> 1
	{1, math.MaxUint64, "0x600060005560016000556000600055", 10818, 19200, nil}, // 1 -> 0 -> 1 -> 0
	{1, 2306, "0x6001600055", 2306, 0, errors.ErrOutOfGas},                     // 1 -> 1 (2300 sentry + 2xPUSH)
	{1, 2307, "0x6001600055", 806, 0, nil},                                     // 1 -> 1 (2301 sentry + 2xPUSH)
}

func TestEIP2200(t *testing.T) {
	for i, tt := range eip2200Tests {
		address := common.BytesToAddress([]byte("contract"))

		db := storage.NewCacheDB(overlaydb.NewOverlayDB(leveldbstore.NewMemLevelDBStore()))
		statedb := storage.NewStateDB(db, common.Hash{}, common.Hash{}, ong.OngBalanceHandle{})
		statedb.CreateAccount(address)
		statedb.SetCode(address, hexutil.MustDecode(tt.input))
		statedb.SetState(address, common.Hash{}, common.BytesToHash([]byte{tt.original}))
		_ = statedb.Commit() // Push the state into the "original" slot

		vmctx := evm.BlockContext{
			CanTransfer: func(evm.StateDB, common.Address, *big.Int) bool { return true },
			Transfer:    func(evm.StateDB, common.Address, common.Address, *big.Int) {},
		}
		var (
			AllEthashProtocolChanges = &params.ChainConfig{big.NewInt(1337), big.NewInt(0), nil, big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0)}
		)
		vmenv := evm.NewEVM(vmctx, evm.TxContext{}, statedb, AllEthashProtocolChanges, evm.Config{ExtraEips: []int{2200}})

		_, gas, err := vmenv.Call(evm.AccountRef(common.Address{}), address, nil, tt.gaspool, new(big.Int))
		if err != tt.failure {
			t.Errorf("test %d: failure mismatch: have %v, want %v", i, err, tt.failure)
		}
		if used := tt.gaspool - gas; used != tt.used {
			t.Errorf("test %d: gas used mismatch: have %v, want %v", i, used, tt.used)
		}
		if refund := vmenv.StateDB.GetRefund(); refund != tt.refund {
			t.Errorf("test %d: gas refund mismatch: have %v, want %v", i, refund, tt.refund)
		}
	}
}

func TestEIP2200RefundAcrossStateDBs(t *testing.T) {
	oldNetwork := config.DefConfig.P2PNode.NetworkId
	config.DefConfig.P2PNode.NetworkId = config.NETWORK_ID_MAIN_NET
	t.Cleanup(func() {
		config.DefConfig.P2PNode.NetworkId = oldNetwork
	})

	address := common.BytesToAddress([]byte("contract"))
	key := common.Hash{}

	db := storage.NewCacheDB(overlaydb.NewOverlayDB(leveldbstore.NewMemLevelDBStore()))
	statedb := storage.NewStateDB(db, common.Hash{}, common.Hash{}, ong.OngBalanceHandle{})
	statedb.SetCode(address, hexutil.MustDecode("0x6001600055"))
	statedb.SetState(address, key, common.BytesToHash([]byte{1}))
	_ = statedb.Commit()

	vmctx := evm.BlockContext{
		CanTransfer: func(evm.StateDB, common.Address, *big.Int) bool { return true },
		Transfer:    func(evm.StateDB, common.Address, common.Address, *big.Int) {},
	}
	chainConfig := &params.ChainConfig{big.NewInt(1337), big.NewInt(0), nil, big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0), big.NewInt(0)}
	call := func(code []byte) (*storage.StateDB, error) {
		statedb := storage.NewStateDBAtHeight(db, common.Hash{}, common.Hash{}, ong.OngBalanceHandle{}, config.GetExecutionAuditFixHeight())
		statedb.SetCode(address, code)
		vmenv := evm.NewEVM(vmctx, evm.TxContext{}, statedb, chainConfig, evm.Config{ExtraEips: []int{2200}})
		_, _, err := vmenv.Call(evm.AccountRef(common.Address{}), address, nil, math.MaxUint64, new(big.Int))
		return statedb, err
	}

	if _, err := call(hexutil.MustDecode("0x6000600055")); err != nil {
		t.Fatalf("first invocation should clear the slot: %v", err)
	}
	second, err := call(hexutil.MustDecode("0x6001600055"))
	if err != nil {
		t.Fatalf("second invocation should reset the slot without refund underflow: %v", err)
	}
	if refund := second.GetRefund(); refund != 0 {
		t.Fatalf("unexpected refund in second invocation: %d", refund)
	}
}
