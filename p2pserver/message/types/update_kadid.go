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
	"io"

	common2 "github.com/ontio/ontology/common"
	"github.com/ontio/ontology/p2pserver/common"
)

type UpdatePeerKeyId struct {
	KadKeyId  *common.PeerKeyId
	Signature []byte
}

// Serialize message payload
func (this *UpdatePeerKeyId) Serialization(sink *common2.ZeroCopySink) {
	this.KadKeyId.Serialization(sink)
	if this.Signature != nil {
		sink.WriteVarBytes(this.Signature)
	}
}

func (this *UpdatePeerKeyId) Deserialization(source *common2.ZeroCopySource) error {
	this.KadKeyId = &common.PeerKeyId{}
	if err := this.KadKeyId.Deserialization(source); err != nil {
		return err
	}
	if source.Len() != 0 {
		signature, _, irregular, eof := source.NextVarBytes()
		if irregular {
			return common2.ErrIrregularData
		}
		if eof {
			return io.ErrUnexpectedEOF
		}
		this.Signature = signature
	}
	return nil
}

func (this *UpdatePeerKeyId) CmdType() string {
	return common.UPDATE_KADID_TYPE
}
