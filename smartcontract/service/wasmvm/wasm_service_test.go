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

package wasmvm

import "testing"

func TestWasmInvocationGasIncludesCodeAndMemory(t *testing.T) {
	cost := wasmInvocationGas(2048, 2*1024*1024)
	expected := uint64(2*CALL_CONTRACT_CODE_GAS_PER_KB + 2*1024*CALL_CONTRACT_MEMORY_GAS_PER_KB)
	if cost != expected {
		t.Fatalf("unexpected invocation gas: got %d, want %d", cost, expected)
	}
}

func TestHostCopyGasTracksBytes(t *testing.T) {
	if cost := hostCopyGas(0); cost != 0 {
		t.Fatalf("unexpected empty copy cost: %d", cost)
	}
	if cost := hostCopyGas(1); cost != HOST_COPY_GAS_PER_KB {
		t.Fatalf("unexpected partial-KB copy cost: %d", cost)
	}
	if cost := hostCopyGas(2049); cost != 3*HOST_COPY_GAS_PER_KB {
		t.Fatalf("unexpected multi-KB copy cost: %d", cost)
	}
}
