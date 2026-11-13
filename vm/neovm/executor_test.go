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

	"github.com/ontio/ontology/vm/neovm/errors"
	"github.com/ontio/ontology/vm/neovm/types"
)

func BenchmarkNewExecutor(b *testing.B) {
	code := []byte{byte(PUSH1)}

	N := 50000
	for i := 0; i < N; i++ {
		code = append(code, byte(PUSH1), byte(ADD))
	}

	for i := 0; i < b.N; i++ {
		exec := NewExecutor(code, VmFeatureFlag{})
		err := exec.Execute()
		if err != nil {
			panic(err)
		}
		val, err := exec.EvalStack.PopAsIntValue()
		if err != nil {
			panic(err)
		}
		if val != types.IntValFromInt(int64(N+1)) {
			panic("wrong result")
		}
	}
}

func BenchmarkNative(b *testing.B) {

	N := 50000

	for i := 0; i < b.N; i++ {
		sum := 0
		for j := 0; j < N; j++ {
			sum += 1
		}
	}
}

// buildNestedStructValue builds struct -> array -> struct nesting, the shape a
// contract can create with NEWSTRUCT/NEWARRAY/SETITEM.
func buildNestedStructValue(depth int) types.VmValue {
	inner := types.VmValueFromInt64(1)
	for i := 0; i < depth; i++ {
		array := types.NewArrayValue()
		_ = array.Append(inner)
		struc := types.NewStructValue()
		_ = struc.Append(types.VmValueFromArrayVal(array))
		inner = types.VmValueFromStructVal(struc)
	}
	return inner
}

func TestEqualOpcodeRejectsDeepValue(t *testing.T) {
	deep := buildNestedStructValue(10000)
	deepCopy := buildNestedStructValue(10000)
	engine := NewExecutor([]byte{byte(EQUAL)}, VmFeatureFlag{})
	if err := engine.EvalStack.Push(deep); err != nil {
		t.Fatal(err)
	}
	if err := engine.EvalStack.Push(deepCopy); err != nil {
		t.Fatal(err)
	}
	if err := engine.Execute(); err != errors.ERR_OVER_MAX_DEPTH {
		t.Fatalf("unexpected error: %v", err)
	}
	if engine.State != FAULT {
		t.Fatalf("unexpected state: %d", engine.State)
	}

	shallow := buildNestedStructValue(2)
	shallowCopy := buildNestedStructValue(2)
	engine = NewExecutor([]byte{byte(EQUAL)}, VmFeatureFlag{})
	if err := engine.EvalStack.Push(shallow); err != nil {
		t.Fatal(err)
	}
	if err := engine.EvalStack.Push(shallowCopy); err != nil {
		t.Fatal(err)
	}
	if err := engine.Execute(); err != nil {
		t.Fatal(err)
	}
	equal, err := engine.EvalStack.PopAsBool()
	if err != nil {
		t.Fatal(err)
	}
	if !equal {
		t.Fatal("equal values must still compare equal")
	}
}
