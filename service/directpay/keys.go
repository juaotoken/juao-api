// Package directpay talks to WeChat Pay (APIv3 Native) and Alipay (当面付)
// directly, without an aggregator. It only handles the provider protocols:
// request signing, response/notification verification and decryption. Order
// bookkeeping and crediting stay in the controller and model layers.
package directpay

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/shopspring/decimal"
)

var whitespace = regexp.MustCompile(`\s+`)

// keyDER returns the DER bytes of a PEM block or of a bare base64 string
// (Alipay shows keys as one base64 line without PEM armor).
func keyDER(value string) ([]byte, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, errors.New("密钥为空")
	}
	if block, _ := pem.Decode([]byte(value)); block != nil {
		return block.Bytes, nil
	}
	der, err := base64.StdEncoding.DecodeString(whitespace.ReplaceAllString(value, ""))
	if err != nil {
		return nil, errors.New("密钥格式无法识别，请粘贴 PEM 或 base64 内容")
	}
	return der, nil
}

// ParseRSAPrivateKey accepts PKCS#8 or PKCS#1, as PEM or bare base64.
func ParseRSAPrivateKey(value string) (*rsa.PrivateKey, error) {
	der, err := keyDER(value)
	if err != nil {
		return nil, err
	}
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		rsaKey, ok := key.(*rsa.PrivateKey)
		if !ok {
			return nil, errors.New("私钥不是 RSA 密钥")
		}
		return rsaKey, nil
	}
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	return nil, errors.New("无法解析 RSA 私钥")
}

// ParseRSAPublicKey accepts a PKIX public key or an X.509 certificate, as PEM
// or bare base64.
func ParseRSAPublicKey(value string) (*rsa.PublicKey, error) {
	der, err := keyDER(value)
	if err != nil {
		return nil, err
	}
	if key, err := x509.ParsePKIXPublicKey(der); err == nil {
		rsaKey, ok := key.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("公钥不是 RSA 密钥")
		}
		return rsaKey, nil
	}
	if key, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return key, nil
	}
	if cert, err := x509.ParseCertificate(der); err == nil {
		if rsaKey, ok := cert.PublicKey.(*rsa.PublicKey); ok {
			return rsaKey, nil
		}
	}
	return nil, errors.New("无法解析 RSA 公钥")
}

// signSHA256WithRSA is the SHA256withRSA signature both providers use.
func signSHA256WithRSA(key *rsa.PrivateKey, message string) (string, error) {
	digest := sha256.Sum256([]byte(message))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(sig), nil
}

func verifySHA256WithRSA(key *rsa.PublicKey, message, signature string) error {
	sig, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return errors.New("签名格式错误")
	}
	digest := sha256.Sum256([]byte(message))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sig); err != nil {
		return errors.New("签名校验失败")
	}
	return nil
}

var yuanPattern = regexp.MustCompile(`^\d+(\.\d{1,2})?$`)

// FenFromYuan converts an order amount in yuan to fen, rounding half away
// from zero (order amounts are stored with two decimals).
func FenFromYuan(yuan float64) int64 {
	return decimal.NewFromFloat(yuan).Mul(decimal.NewFromInt(100)).Round(0).IntPart()
}

// FenFromYuanString parses a provider amount such as "12.34" exactly.
func FenFromYuanString(value string) (int64, error) {
	if !yuanPattern.MatchString(value) {
		return 0, fmt.Errorf("金额格式错误: %q", value)
	}
	amount, err := decimal.NewFromString(value)
	if err != nil {
		return 0, err
	}
	return amount.Mul(decimal.NewFromInt(100)).IntPart(), nil
}

// YuanString formats fen as a yuan string with two decimals.
func YuanString(fen int64) string {
	return fmt.Sprintf("%d.%02d", fen/100, fen%100)
}
