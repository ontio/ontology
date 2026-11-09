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
