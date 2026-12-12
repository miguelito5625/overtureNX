package nex

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/rc4"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"time"
)

const (
	// Standard Switch Quazal Rendez-Vous (Secure Server) PID (matches Nextendo/Nintendo Switch NEX 4)
	SwitchSecureServerPID uint64 = 2
	SwitchAuthServerPID   uint64 = 1
)

type KerberosTicket struct {
	SessionKey []byte
	SourcePID  uint64
	TargetPID  uint64
	IssuedAt   time.Time
}

// EncryptKerberos encrypts plaintext with RC4(key) and appends HMAC-MD5(key, ciphertext).
func EncryptKerberos(key, plaintext []byte) ([]byte, error) {
	c, err := rc4.NewCipher(key)
	if err != nil {
		return nil, err
	}
	ct := make([]byte, len(plaintext))
	c.XORKeyStream(ct, plaintext)

	mac := hmac.New(md5.New, key)
	mac.Write(ct)
	sig := mac.Sum(nil)
	return append(ct, sig...), nil
}

// DecryptKerberos verifies trailing HMAC-MD5(key, ciphertext) and decrypts RC4(key).
func DecryptKerberos(key, data []byte) ([]byte, error) {
	if len(data) < 16 {
		return nil, fmt.Errorf("kerberos data too short (%d)", len(data))
	}
	ct := data[:len(data)-16]
	gotSig := data[len(data)-16:]

	mac := hmac.New(md5.New, key)
	mac.Write(ct)
	expSig := mac.Sum(nil)
	if !hmac.Equal(gotSig, expSig) {
		return nil, fmt.Errorf("kerberos HMAC mismatch")
	}

	c, err := rc4.NewCipher(key)
	if err != nil {
		return nil, err
	}
	pt := make([]byte, len(ct))
	c.XORKeyStream(pt, ct)
	return pt, nil
}

// DeriveSwitchPasswordKey computes MD5(MD5(password) + uint64_le(pid)) per Nintendo Switch NEX spec.
func DeriveSwitchPasswordKey(password string, pid uint64) []byte {
	h1 := md5.Sum([]byte(password))
	buf := make([]byte, 16+8)
	copy(buf[:16], h1[:])
	binary.LittleEndian.PutUint64(buf[16:], pid)
	h2 := md5.Sum(buf)
	return h2[:]
}

// BuildSwitchTicket builds a Switch Kerberos ticket (NEX 4 / Switch wire format).
// Returns: encryptedOuterTicket, sourceKeyHex, sessionKey, error.
func BuildSwitchTicket(serverTargetKey []byte, sourcePID, targetPID uint64) ([]byte, string, []byte, error) {
	sessionKey := make([]byte, 32)
	_, _ = rand.Read(sessionKey)

	// Switch NEX 4 requires a 32-byte source key (pSourceKey = 64 hex chars);
	// a 16-byte key causes the console to reject the Kerberos ticket.
	sourceKey := make([]byte, 32)
	_, _ = rand.Read(sourceKey)

	randomKey := make([]byte, 16)
	_, _ = rand.Read(randomKey)

	// Internal ticket info: DateTime(8) + SourcePID(8) + SessionKey(32)
	infoOut := NewStreamOut()
	infoOut.DateTime(time.Now().UTC())
	infoOut.U64(sourcePID)
	infoOut.Raw(sessionKey)

	// Internal key = MD5(serverTargetKey + randomKey)
	kMix := md5.Sum(append(append([]byte{}, serverTargetKey...), randomKey...))
	encInternalInfo, err := EncryptKerberos(kMix[:], infoOut.Bytes())
	if err != nil {
		return nil, "", nil, err
	}

	internalOut := NewStreamOut()
	internalOut.Buffer(randomKey)
	internalOut.Buffer(encInternalInfo)

	// Outer ticket plaintext: SessionKey(32) + TargetPID(8) + Buffer(internalTicket)
	outerOut := NewStreamOut()
	outerOut.Raw(sessionKey)
	outerOut.U64(targetPID)
	outerOut.Buffer(internalOut.Bytes())

	encOuter, err := EncryptKerberos(sourceKey, outerOut.Bytes())
	if err != nil {
		return nil, "", nil, err
	}
	return encOuter, hex.EncodeToString(sourceKey), sessionKey, nil
}

// ParseInternalTicket decrypts the internal Kerberos ticket sent by a Switch client during Secure CONNECT.
func ParseInternalTicket(serverTargetKey, internalData []byte) (*KerberosTicket, error) {
	in := NewStreamIn(internalData)
	randomKey, err := in.Buffer()
	if err != nil {
		return nil, fmt.Errorf("read randomKey: %w", err)
	}
	encInfo, err := in.Buffer()
	if err != nil {
		return nil, fmt.Errorf("read encInfo: %w", err)
	}
	kMix := md5.Sum(append(append([]byte{}, serverTargetKey...), randomKey...))
	pt, err := DecryptKerberos(kMix[:], encInfo)
	if err != nil {
		return nil, fmt.Errorf("decrypt internal ticket: %w", err)
	}
	pi := NewStreamIn(pt)
	_, err = pi.U64() // timestamp
	if err != nil {
		return nil, err
	}
	srcPID, err := pi.U64()
	if err != nil {
		return nil, err
	}
	sessKey, err := pi.ReadBytes(32)
	if err != nil {
		return nil, err
	}
	return &KerberosTicket{
		SessionKey: sessKey,
		SourcePID:  srcPID,
		TargetPID:  SwitchSecureServerPID,
		IssuedAt:   time.Now(),
	}, nil
}
