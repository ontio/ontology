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

package neovm

import (
	"github.com/ontio/ontology/common/config"
	"github.com/ontio/ontology/errors"
	vm "github.com/ontio/ontology/vm/neovm"
)

func StoreGasCost(gasTable map[string]uint64, engine *vm.Executor) (uint64, error) {
	key, err := engine.EvalStack.PeekAsBytes(1)
	if err != nil {
		return 0, err
	}
	value, err := engine.EvalStack.PeekAsBytes(2)
	if err != nil {
		return 0, err
	}
	if putCost, ok := gasTable[STORAGE_PUT_NAME]; ok {
		return uint64((len(key)+len(value)-1)/1024+1) * putCost, nil
	} else {
		return uint64(0), errors.NewErr("[StoreGasCost] get STORAGE_PUT_NAME gas failed")
	}
}

func GasPrice(gasTable map[string]uint64, engine *vm.Executor, name string, height uint32) (uint64, error) {
	switch name {
	case STORAGE_PUT_NAME:
		return StoreGasCost(gasTable, engine)
	case CAT_NAME:
		if height < config.GetExecutionAuditFixHeight() {
			return OPCODE_GAS, nil
		}
		cost, err := CatGasCost(engine)
		if err != nil {
			// The operands are not readable byte arrays. Charge the flat opcode price
			// and let the VM fail the execution the same way as before this fix.
			return OPCODE_GAS, nil
		}
		return cost, nil
	default:
		if value, ok := gasTable[name]; ok {
			return value, nil
		}
		return OPCODE_GAS, nil
	}
}

// VariableGasOpcode reports whether the gas price of the opcode depends on its operands.
// Such opcodes must be repriced on every execution instead of reusing the cached price,
// see NeoVmService.Invoke.
func VariableGasOpcode(op vm.OpCode) bool {
	return op == vm.CAT
}

// CatGasCost prices CAT by the length of the byte array it materializes.
// APPEND is intentionally not priced by the size of its operands: it only stores a
// reference into a container capped at MAX_ARRAY_SIZE and does not copy the payload,
// which has already been paid for when the operand was created.
func CatGasCost(engine *vm.Executor) (uint64, error) {
	left, err := engine.EvalStack.PeekAsBytes(0)
	if err != nil {
		return 0, err
	}
	right, err := engine.EvalStack.PeekAsBytes(1)
	if err != nil {
		return 0, err
	}
	size := uint64(len(left) + len(right))
	return (size + 1023) / 1024 * MEMORY_OP_GAS_PER_KB, nil
}

func VerifyMultiSigAttemptGas(keyCount, threshold uint64) uint64 {
	return keyCount * threshold * RUNTIME_VERIFYMUTISIG_VERIFY_GAS
}
