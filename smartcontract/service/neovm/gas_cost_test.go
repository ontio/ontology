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
	"testing"

	vm "github.com/ontio/ontology/vm/neovm"
)

func TestVerifyMultiSigGasCostByAttempt(t *testing.T) {
	gasTable := map[string]uint64{RUNTIME_VERIFYMUTISIG_NAME: RUNTIME_VERIFYMUTISIG_GAS}
	legacyCost, err := GasPrice(gasTable, nil, RUNTIME_VERIFYMUTISIG_NAME, 0)
	if err != nil {
		t.Fatal(err)
	}
	if legacyCost != RUNTIME_VERIFYMUTISIG_GAS {
		t.Fatalf("unexpected legacy cost: got %d", legacyCost)
	}

	expected := 2 * 4 * RUNTIME_VERIFYMUTISIG_VERIFY_GAS
	if cost := VerifyMultiSigAttemptGas(4, 2); cost != expected {
		t.Fatalf("unexpected dynamic verification cost: got %d, want %d", cost, expected)
	}
}

func TestCatGasCostByBytes(t *testing.T) {
	engine := vm.NewExecutor(nil, vm.VmFeatureFlag{})
	if err := engine.EvalStack.PushBytes(make([]byte, 1024)); err != nil {
		t.Fatal(err)
	}
	if err := engine.EvalStack.PushBytes(make([]byte, 2048)); err != nil {
		t.Fatal(err)
	}
	// CAT concatenates both operands, so 1KB + 2KB must be priced as 3KB.
	cost, err := CatGasCost(engine)
	if err != nil {
		t.Fatal(err)
	}
	if want := 3 * MEMORY_OP_GAS_PER_KB; cost != want {
		t.Fatalf("unexpected CAT cost: got %d, want %d", cost, want)
	}
}

func TestVariableGasOpcode(t *testing.T) {
	if !VariableGasOpcode(vm.CAT) {
		t.Fatal("CAT must be repriced on every execution")
	}
	if VariableGasOpcode(vm.APPEND) {
		t.Fatal("APPEND does not copy its operand and must keep a constant price")
	}
}

func TestNativeInvokeAndAppCallTrackInputSize(t *testing.T) {
	if got := nativeInvokeArgsGas(1); got != NATIVE_INVOKE_PER_KB_GAS {
		t.Fatalf("unexpected native argument gas: %d", got)
	}
	if got := nativeInvokeArgsGas(2049); got != 3*NATIVE_INVOKE_PER_KB_GAS {
		t.Fatalf("unexpected multi-KB native argument gas: %d", got)
	}
	if got := appCallCodeGas(PER_UNIT_CODE_LEN * 3); got != 3*UINT_INVOKE_CODE_LEN_GAS {
		t.Fatalf("unexpected appcall code gas: %d", got)
	}
}
