package scale

import "errors"

var dtlserrors = struct {
	ErrCCMInvalidBlockSize, ErrCCMInvalidTagSize,
	ErrCCMInvalidNonceSize, ErrCCMPlaintextTooLong, ErrCCMCiphertextTooShort,
	ErrCCMCiphertextTooLong, ErrCCMOpen error
}{
	errors.New("ccm: NewCCM requires 128-bit block cipher"),
	errors.New("ccm: tagsize must be 4, 6, 8, 10, 12, 14, or 16"),
	errors.New("ccm: invalid nonce size"),
	errors.New("ccm: plaintext too large"),
	errors.New("ccm: ciphertext too short"),
	errors.New("ccm: ciphertext too long"),
	errors.New("ccm: message authentication failed"),
}
