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

package ledgerstore

import (
	"math/rand"
	"testing"

	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/merkle"
	"github.com/stretchr/testify/assert"
)

func TestStateMerkleRoot(t *testing.T) {
	teststatemerkleroot := func(H, effectiveStateHashHeight uint32) {
		diffHashes := make([]common.Uint256, 0, H)
		for i := uint32(0); i < H; i++ {
			var hash common.Uint256
			rand.Read(hash[:])
			diffHashes = append(diffHashes, hash)
		}
		db := NewMemStateStore(effectiveStateHashHeight)
		for h, hash := range diffHashes[:effectiveStateHashHeight] {
			height := uint32(h)
			db.NewBatch()
			db.AddStateMerkleTreeRoot(height, hash)
			db.CommitTo()
			root, _ := db.GetStateMerkleRoot(height)
			assert.Equal(t, root, hash)
			assert.Equal(t, uint32(0), db.deltaMerkleTree.TreeSize())
		}

		merkleTree := merkle.NewTree(0, nil, nil)
		for h, hash := range diffHashes[effectiveStateHashHeight:] {
			height := uint32(h) + effectiveStateHashHeight
			merkleTree.AppendHash(hash)
			root1 := db.GetStateMerkleRootWithNewHash(hash)
			db.NewBatch()
			db.AddStateMerkleTreeRoot(height, hash)
			db.CommitTo()
			root2, _ := db.GetStateMerkleRoot(height)
			root3 := merkleTree.Root()

			assert.Equal(t, root1, root2)
			assert.Equal(t, root1, root3)
		}
	}

	for i := 0; i < 200; i++ {
		teststatemerkleroot(1024, uint32(i))
		h := rand.Uint32()%1000 + 1
		eff := rand.Uint32() % h
		teststatemerkleroot(h, eff)
	}

}

func TestStateMerkleRootAppendIsHeightIdempotent(t *testing.T) {
	store := NewMemStateStore(0)
	store.NewBatch()
	store.AddStateMerkleTreeRoot(1, common.Uint256{1})
	if err := store.CommitTo(); err != nil {
		t.Fatal(err)
	}
	store.NewBatch()
	store.AddStateMerkleTreeRoot(1, common.Uint256{1})
	if err := store.CommitTo(); err != nil {
		t.Fatal(err)
	}
	if got := store.deltaMerkleTree.TreeSize(); got != 2 {
		t.Fatalf("state merkle root appended twice: size=%d", got)
	}
}
