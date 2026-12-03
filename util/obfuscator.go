// Copyright 2024 The Casdoor Authors. All Rights Reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//      http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package util

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"encoding/hex"
	"errors"
	"fmt"
)

var (
	ErrInvalidPasswordObfuscator = errors.New("the password obfuscator of the organization is invalid")
	ErrInvalidPasswordCipher     = errors.New("the password is not encrypted with the password obfuscator of the organization")
)

var passwordObfuscatorKeyLengths = map[string]int{
	"DES": 16,
	"AES": 32,
}

func CheckPasswordObfuscator(passwordObfuscatorType string, passwordObfuscatorKey string) (int, error) {
	if passwordObfuscatorType == "Plain" || passwordObfuscatorType == "" {
		return 0, nil
	}

	keyLength, ok := passwordObfuscatorKeyLengths[passwordObfuscatorType]
	if !ok {
		return 0, fmt.Errorf("%w: unsupported type %s", ErrInvalidPasswordObfuscator, passwordObfuscatorType)
	}

	if _, err := hex.DecodeString(passwordObfuscatorKey); err != nil || len(passwordObfuscatorKey) != keyLength {
		return keyLength, fmt.Errorf("%w: the %s key should be %d hexadecimal characters", ErrInvalidPasswordObfuscator, passwordObfuscatorType, keyLength)
	}

	return keyLength, nil
}

func unPaddingPkcs7(s []byte, blockSize int) ([]byte, error) {
	length := len(s)
	if length == 0 {
		return nil, fmt.Errorf("the password ciphertext has an invalid padding, please check the password obfuscator key")
	}

	unPadding := int(s[length-1])
	if unPadding == 0 || unPadding > blockSize || unPadding > length || !bytes.Equal(s[length-unPadding:], bytes.Repeat([]byte{s[length-1]}, unPadding)) {
		return nil, fmt.Errorf("the password ciphertext has an invalid padding, please check the password obfuscator key")
	}

	return s[:length-unPadding], nil
}

func decryptDesOrAes(passwordCipher string, block cipher.Block) (string, error) {
	passwordCipherBytes, err := hex.DecodeString(passwordCipher)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrInvalidPasswordCipher, err.Error())
	}

	if len(passwordCipherBytes) < block.BlockSize() {
		return "", fmt.Errorf("%w: the password ciphertext should contain a random hexadecimal string of length %d at the beginning", ErrInvalidPasswordCipher, block.BlockSize()*2)
	}

	iv := passwordCipherBytes[:block.BlockSize()]
	password := passwordCipherBytes[block.BlockSize():]
	if len(password) == 0 || len(password)%block.BlockSize() != 0 {
		return "", fmt.Errorf("%w: the password ciphertext should be a non-empty hexadecimal string whose length is a multiple of %d after the random string", ErrInvalidPasswordCipher, block.BlockSize()*2)
	}

	mode := cipher.NewCBCDecrypter(block, iv)
	mode.CryptBlocks(password, password)

	password, err = unPaddingPkcs7(password, block.BlockSize())
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrInvalidPasswordCipher, err.Error())
	}

	return string(password), nil
}

func GetUnobfuscatedPassword(passwordObfuscatorType string, passwordObfuscatorKey string, passwordCipher string) (string, error) {
	if passwordObfuscatorType == "Plain" || passwordObfuscatorType == "" {
		return passwordCipher, nil
	} else if passwordObfuscatorType == "DES" || passwordObfuscatorType == "AES" {
		key, err := hex.DecodeString(passwordObfuscatorKey)
		if err != nil {
			return "", fmt.Errorf("%w: %s", ErrInvalidPasswordObfuscator, err.Error())
		}

		var block cipher.Block
		if passwordObfuscatorType == "DES" {
			block, err = des.NewCipher(key)
		} else {
			block, err = aes.NewCipher(key)
		}
		if err != nil {
			return "", fmt.Errorf("%w: %s", ErrInvalidPasswordObfuscator, err.Error())
		}

		return decryptDesOrAes(passwordCipher, block)
	} else {
		return "", fmt.Errorf("%w: unsupported type %s", ErrInvalidPasswordObfuscator, passwordObfuscatorType)
	}
}
