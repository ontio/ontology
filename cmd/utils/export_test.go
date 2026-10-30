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

package utils

import (
	"bytes"
	cryptorand "crypto/rand"
	"testing"

	p2pcommon "github.com/ontio/ontology/p2pserver/common"
)

func TestExportBlockMetadataVersion(t *testing.T) {
	metadata := NewExportBlockMetadata()
	metadata.StartBlockHeight = 10
	metadata.EndBlockHeight = 20

	var encoded bytes.Buffer
	if err := metadata.Serialize(&encoded); err != nil {
		t.Fatal(err)
	}

	var decoded ExportBlockMetadata
	if err := decoded.Deserialize(bytes.NewReader(encoded.Bytes())); err != nil {
		t.Fatal(err)
	}
	if decoded.Version != 2 {
		t.Fatalf("unexpected export metadata version: %d", decoded.Version)
	}
	if decoded.StartBlockHeight != 10 || decoded.EndBlockHeight != 20 {
		t.Fatalf("unexpected height range: %d-%d", decoded.StartBlockHeight, decoded.EndBlockHeight)
	}
}

func TestZLibDecompressRejectsOversizedOutput(t *testing.T) {
	payload := make([]byte, p2pcommon.MAX_MSG_LEN+1)
	compressed, err := ZLibCompress(payload)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ZLibDecompress(compressed); err == nil {
		t.Fatal("oversized decompressed block must be rejected")
	}
}

func TestZLibDecompressAcceptsCompressedOutputAboveOriginalLimit(t *testing.T) {
	payload := make([]byte, p2pcommon.MAX_MSG_LEN)
	if _, err := cryptorand.Read(payload); err != nil {
		t.Fatal(err)
	}
	compressed, err := ZLibCompress(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(compressed) <= p2pcommon.MAX_MSG_LEN {
		t.Fatalf("expected zlib wrapper overhead, compressed length is %d", len(compressed))
	}
	if len(compressed) >= 2*p2pcommon.MAX_MSG_LEN {
		t.Fatalf("compressed payload unexpectedly exceeds two-times limit: %d", len(compressed))
	}
	decompressed, err := ZLibDecompress(compressed)
	if err != nil {
		t.Fatal(err)
	}
	if len(decompressed) != len(payload) {
		t.Fatalf("decompressed length is %d, want %d", len(decompressed), len(payload))
	}
}
