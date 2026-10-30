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

package governance

import "testing"

func TestValidGlobalParamSplit(t *testing.T) {
	if !validGlobalParamSplit(40, 60) {
		t.Fatal("valid split was rejected")
	}
	if validGlobalParamSplit(^uint32(0), 101) {
		t.Fatal("overflowing split was accepted")
	}
	if validGlobalParamSplit(101, ^uint32(0)-100) {
		t.Fatal("out-of-range split was accepted")
	}
}
