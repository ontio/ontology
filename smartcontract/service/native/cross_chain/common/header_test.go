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

package common

import (
	"testing"

	"github.com/ontio/ontology/common"
	ctypes "github.com/ontio/ontology/core/types"
)

func TestHeaderRejectsExcessiveMultiSigCounts(t *testing.T) {
	header := new(Header)
	sink := common.NewZeroCopySink(nil)
	header.serializationUnsigned(sink)
	sink.WriteVarUint(ctypes.MAX_HEADER_MULTI_SIG_KEYS + 1)

	var decoded Header
	if err := decoded.Deserialization(common.NewZeroCopySource(sink.Bytes())); err == nil {
		t.Fatal("excessive bookkeeper count must be rejected")
	}

	sink = common.NewZeroCopySink(nil)
	header.serializationUnsigned(sink)
	sink.WriteVarUint(0)
	sink.WriteVarUint(ctypes.MAX_HEADER_MULTI_SIG_KEYS + 1)

	decoded = Header{}
	if err := decoded.Deserialization(common.NewZeroCopySource(sink.Bytes())); err == nil {
		t.Fatal("excessive signature count must be rejected")
	}

	sink = common.NewZeroCopySink(nil)
	header.serializationUnsigned(sink)
	sink.WriteVarUint(2)

	decoded = Header{}
	if err := decoded.Deserialization(common.NewZeroCopySource(sink.Bytes())); err == nil {
		t.Fatal("bookkeeper count exceeding remaining bytes must be rejected")
	}
}
