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

package vbft

import "testing"

func TestMsgPoolKeepsSubmitForSealedBlock(t *testing.T) {
	server := &Server{vbftCtx: &VbftContext{BlockNum: 11}}
	pool := newMsgPool(server, 16)
	pool.AddMsg(&blockSubmitMsg{Submitter: 1, BlockNum: 10})

	if len(pool.GetBlockSubmitMsgs(10)) != 1 {
		t.Fatal("state-root submission for the sealed block was dropped")
	}
}
