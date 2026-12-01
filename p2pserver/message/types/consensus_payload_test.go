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

package types

import (
	"testing"

	"github.com/ontio/ontology/account"
	"github.com/ontio/ontology/common"
	"github.com/ontio/ontology/core/signature"
	common2 "github.com/ontio/ontology/p2pserver/common"
	"github.com/stretchr/testify/require"
)

func TestConsensusPayloadPeerIdIsSigned(t *testing.T) {
	owner := account.NewAccount("")
	payload := &ConsensusPayload{
		Data:   []byte("consensus"),
		Owner:  owner.PublicKey,
		PeerId: common2.PseudoPeerIdFromUint64(1),
	}

	sink := common.NewZeroCopySink(nil)
	payload.SerializationUnsigned(sink)
	var err error
	payload.Signature, err = signature.Sign(owner, sink.Bytes())
	require.NoError(t, err)

	payload.Relayed = true
	var decoded ConsensusPayload
	require.NoError(t, decoded.Deserialization(common.NewZeroCopySource(payload.ToArray())))
	require.Equal(t, payload.PeerId, decoded.PeerId)
	require.False(t, decoded.Relayed)
	require.NoError(t, decoded.Verify())

	decoded.PeerId = common2.PseudoPeerIdFromUint64(2)
	require.Error(t, decoded.Verify())
}
