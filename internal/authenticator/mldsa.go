package authenticator

import (
	"crypto/mldsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrMLDSAVerification = errors.New("ml-dsa verification failed")
	ErrMLDSAKeyNotPEM    = errors.New("ml-dsa public key must be PEM encoded")
	ErrNotMLDSAKey       = errors.New("key is not an ml-dsa public key")
	ErrMLDSAKeyMismatch  = errors.New("ml-dsa key does not match the signing method")
)

// SigningMethodMLDSA is the post-quantum signature scheme ML-DSA (FIPS 204) for JWT,
// with the algorithm names and the empty context of RFC 9964.
type SigningMethodMLDSA struct {
	params mldsa.Parameters
}

// golang-jwt has no ML-DSA, and it refuses a token with an unknown algorithm even when
// it only reads the claims, as the ACL of the auto authenticator does.
// nolint: gochecknoinits
func init() {
	for _, params := range []mldsa.Parameters{mldsa.MLDSA44(), mldsa.MLDSA65(), mldsa.MLDSA87()} {
		method := SigningMethodMLDSA{params: params}

		jwt.RegisterSigningMethod(method.Alg(), func() jwt.SigningMethod { return method })
	}
}

// Alg returns the name of the algorithm, for example ML-DSA-65.
func (m SigningMethodMLDSA) Alg() string {
	return m.params.String()
}

// Verify checks the signature with an *mldsa.PublicKey that has the parameters of the method.
func (m SigningMethodMLDSA) Verify(signingString string, sig []byte, key any) error {
	publicKey, ok := key.(*mldsa.PublicKey)
	if !ok || publicKey.Parameters() != m.params {
		return fmt.Errorf("%s needs an ml-dsa public key of its own kind: %w", m.Alg(), jwt.ErrInvalidKeyType)
	}

	if err := mldsa.Verify(publicKey, []byte(signingString), sig, nil); err != nil {
		return fmt.Errorf("%w: %w", ErrMLDSAVerification, err)
	}

	return nil
}

// Sign signs with an *mldsa.PrivateKey that has the parameters of the method.
func (m SigningMethodMLDSA) Sign(signingString string, key any) ([]byte, error) {
	privateKey, ok := key.(*mldsa.PrivateKey)
	if !ok || privateKey.PublicKey().Parameters() != m.params {
		return nil, fmt.Errorf("%s needs an ml-dsa private key of its own kind: %w", m.Alg(), jwt.ErrInvalidKeyType)
	}

	// nolint: exhaustruct_v5
	sig, err := privateKey.Sign(nil, []byte(signingString), &mldsa.Options{})
	if err != nil {
		return nil, fmt.Errorf("ml-dsa signing failed: %w", err)
	}

	return sig, nil
}

// parseMLDSAPublicKeyFromPEM reads a PKIX public key and checks that it belongs to the given method.
func parseMLDSAPublicKeyFromPEM(method string, raw []byte) (*mldsa.PublicKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, ErrMLDSAKeyNotPEM
	}

	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parsing ml-dsa public key failed: %w", err)
	}

	key, ok := parsed.(*mldsa.PublicKey)
	if !ok {
		return nil, ErrNotMLDSAKey
	}

	if key.Parameters().String() != method {
		return nil, fmt.Errorf("%w: %s key for %s", ErrMLDSAKeyMismatch, key.Parameters(), method)
	}

	return key, nil
}
