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
	"testing"

	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/core/store"
	"github.com/ontio/ontology/core/store/overlaydb"
	"github.com/ontio/ontology/core/types"
	"github.com/stretchr/testify/assert"
)

func TestVerifyStateMerkleRootRejectsLegacyEmpty(t *testing.T) {
	block := &types.Block{
		Header:       &types.Header{Height: 1},
		Transactions: []*types.Transaction{{}},
	}
	result := store.ExecuteResult{
		WriteSet:   overlaydb.NewMemDB(0, 0),
		MerkleRoot: common.Uint256{1},
	}

	err := verifyStateMerkleRoot(block, result, common.UINT256_EMPTY)
	assert.ErrorContains(t, err, "state merkle root mismatch")
	assert.NoError(t, verifyStateMerkleRoot(block, result, result.MerkleRoot))
}
