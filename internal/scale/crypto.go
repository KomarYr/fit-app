package scale

import (
	"crypto/aes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"slices"
)

type SessionKeys struct {
	DevKey []byte // 16B - device → app encryption key
	AppKey []byte // 16B - app → device encryption key
	DevIv  []byte // 4B
	AppIv  []byte // 4B
}

func DeriveLoginKeys(token, app_rand, dev_rand []byte) *SessionKeys {
	result := hkdfSHA256(token, slices.Concat(app_rand, dev_rand), []byte("mible-login-info"), 64)

	return &SessionKeys{
		DevKey: result[0:16],
		AppKey: result[16:32],
		DevIv:  result[32:36],
		AppIv:  result[36:40],
	}
}

func hmacSHA256(key, message []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(message)
	return m.Sum(nil)
}

func hkdfSHA256(ikm, salt, info []byte, n int) []byte {
	mac := hmacSHA256

	prk := mac(salt, ikm)
	var out, prev []byte
	for i := byte(1); len(out) < n; i++ {
		prev = mac(prk, slices.Concat(prev, info, []byte{i}))
		out = append(out, prev...)
	}
	return out[:n]
}

func DecryptCMTP(keys *SessionKeys, wire []byte) ([]byte, error) {
	// Decrypt a CMTP message from the device.

	// iter(2) + at least tag(4)
	if len(wire) < 6 {
		return nil, fmt.Errorf("length of wire must be at least 6 bytes")
	}

	// wire = iter(2B little-endian) || ciphertext || tag(4B)
	iter := wire[:2]
	body := wire[2:]

	// dev_iv(4) || zeros(4) || iter(2) || zeros(2) = 12B
	nonce := make([]byte, 12)
	copy(nonce[:4], keys.DevIv) // 4 bytes
	// nonce[4:8] stay zero
	copy(nonce[8:10], iter) // 2 bytes
	// nonce[10:12] stay zero

	block, err := aes.NewCipher(keys.DevKey)
	if err != nil {
		return nil, fmt.Errorf("create cipher block error: %w", err)
	}

	cipher, err := NewCCM(block, 4, 12)
	if err != nil {
		return nil, fmt.Errorf("CCM cipher error: %w", err)
	}

	plaintext, err := cipher.Open(nil, nonce, body, nil)
	if err != nil {
		return nil, fmt.Errorf("decryption ciphertext error: %w", err)
	}
	return plaintext, nil
}

// Encrypt a plaintext command for sending to device.
func EncryptForDevice(keys SessionKeys, iterCounter int, plaintext []byte) ([]byte, error) {
	// iter(2B little-endian)
	if iterCounter < 0 || iterCounter > 0xffff {
		return nil, fmt.Errorf("iterCounter must be 0...65535, got %d", iterCounter)
	}
	int16Iter := uint16(iterCounter)
	iterBytes := make([]byte, 2)
	binary.LittleEndian.PutUint16(iterBytes, int16Iter)

	// dev_iv(4) || zeros(4) || iter(2) || zeros(2) = 12B
	nonce := make([]byte, 12)
	copy(nonce[:4], keys.AppIv) // 4 bytes
	// nonce[4:8] stay zero
	copy(nonce[8:10], iterBytes) // 2 bytes
	// nonce[10:12] stay zero

	if len(nonce) == 0 {
		return nil, fmt.Errorf("nonce is empty")
	}

	block, err := aes.NewCipher(keys.AppKey)
	if err != nil {
		return nil, fmt.Errorf("create cipher block error: %w", err)
	}

	cipher, err := NewCCM(block, 4, 12)
	if err != nil {
		return nil, fmt.Errorf("CCM cipher error: %w", err)
	}

	// iter(2B little-endian) || ciphertext || tag(4B)
	result := make([]byte, 0, 2+len(plaintext)+4)
	result = append(result, iterBytes...)
	// Seal will append encoded text to result
	return cipher.Seal(result, nonce, plaintext, nil), nil
}

func (keys *SessionKeys) VerifyRemote(devRand, appRand, remoteInfo []byte) bool {
	msg := slices.Concat(devRand, appRand)
	expectedRemote := hmacSHA256(keys.DevKey, msg)

	return slices.Equal(remoteInfo, expectedRemote)
}

func (keys *SessionKeys) OurInfo(appRand, devRand []byte) []byte {
	msg := slices.Concat(appRand, devRand)
	return hmacSHA256(keys.AppKey, msg)
}
