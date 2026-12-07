package password

import (
	"golang.org/x/crypto/bcrypt"
)

type Bcrypt struct{}

func (Bcrypt) Verify(hash, password string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// Hash uses bcrypt's current default cost and rejects passwords bcrypt cannot handle.
func (Bcrypt) Hash(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}
