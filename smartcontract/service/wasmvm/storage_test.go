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

func TestStorageReadGasCostTracksCopiedBytes(t *testing.T) {
	if cost := storageReadGasCost(0); cost != 0 {
		t.Fatalf("unexpected empty read cost: %d", cost)
	}
	if cost := storageReadGasCost(1); cost != STORAGE_GET_PER_KB_GAS {
		t.Fatalf("unexpected partial-KB read cost: %d", cost)
	}
	if cost := storageReadGasCost(2048); cost != 2*STORAGE_GET_PER_KB_GAS {
		t.Fatalf("unexpected multi-KB read cost: %d", cost)
	}
}
