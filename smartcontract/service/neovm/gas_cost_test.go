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
)

func TestVerifyMultiSigGasCostByAttempt(t *testing.T) {
	gasTable := map[string]uint64{RUNTIME_VERIFYMUTISIG_NAME: RUNTIME_VERIFYMUTISIG_GAS}
	legacyCost, err := GasPrice(gasTable, nil, RUNTIME_VERIFYMUTISIG_NAME)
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
