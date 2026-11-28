// Package id generates ULIDs used as primary keys so a later secondary
// controller can merge rows without a central sequence.
package id

import (
	"crypto/rand"
	"time"

	"github.com/oklog/ulid/v2"
)

// New returns a new ULID string. crypto/rand failure is fatal: the process
// cannot safely mint identifiers without entropy.
func New() string {
	id, err := ulid.New(ulid.Timestamp(time.Now().UTC()), rand.Reader)
	if err != nil {
		panic("order: ulid entropy: " + err.Error())
	}
	return id.String()
}
