// Package blockchain implementa o ledger do consórcio: chaves e assinaturas,
// transações, blocos, regras de negócio e consenso por Prova de Autoridade.
// Não faz comunicação de rede; isso fica no servidor de cada empresa.
//
// Este arquivo cuida da criptografia: chaves ECDSA (P-256), endereço, hash
// SHA-256 e assinaturas.
package blockchain

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Gera um novo par de chaves ECDSA (curva P-256)
func GeraChave() (*ecdsa.PrivateKey, error) {
	return ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
}

// Grava a chave privada num arquivo PEM, que só o dono pode ler
func SalvaChave(caminho string, chave *ecdsa.PrivateKey) error {
	der, err := x509.MarshalECPrivateKey(chave)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(caminho), 0o700); err != nil {
		return err
	}
	bloco := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})
	return os.WriteFile(caminho, bloco, 0o600)
}

// CarregaChave lê uma chave privada gravada por SalvaChave
func CarregaChave(caminho string) (*ecdsa.PrivateKey, error) {
	dados, err := os.ReadFile(caminho)
	if err != nil {
		return nil, err
	}
	bloco, _ := pem.Decode(dados)
	if bloco == nil {
		return nil, fmt.Errorf("%s nao contem uma chave PEM", caminho)
	}
	return x509.ParseECPrivateKey(bloco.Bytes)
}

// Chave pública em hexadecimal, formato usado nas transações e no gênese
func ChavePublicaHex(pub *ecdsa.PublicKey) string {
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(der)
}

// Converte a chave pública de hexadecimal para ECDSA (só P-256)
func lePublica(chaveHex string) (*ecdsa.PublicKey, error) {
	der, err := hex.DecodeString(chaveHex)
	if err != nil {
		return nil, errors.New("chave publica nao esta em hexadecimal")
	}
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, errors.New("chave publica invalida")
	}
	pub, ok := k.(*ecdsa.PublicKey)
	if !ok || pub.Curve != elliptic.P256() {
		return nil, errors.New("chave publica nao e ECDSA P-256")
	}
	return pub, nil
}

// Endereço no ledger: 20 primeiros bytes do SHA-256 da chave pública
func Endereco(chavePublicaHex string) string {
	der, err := hex.DecodeString(chavePublicaHex)
	if err != nil || len(der) == 0 {
		return ""
	}
	h := sha256.Sum256(der)
	return hex.EncodeToString(h[:20])
}

// Hash devolve o SHA-256 dos dados em hexadecimal (64 caracteres)
func Hash(dados []byte) string {
	h := sha256.Sum256(dados)
	return hex.EncodeToString(h[:])
}

// Assina o hash com a chave privada (assinatura em hexadecimal)
func AssinaHash(chave *ecdsa.PrivateKey, hashHex string) (string, error) {
	h, err := hex.DecodeString(hashHex)
	if err != nil {
		return "", err
	}
	assinatura, err := ecdsa.SignASN1(rand.Reader, chave, h)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(assinatura), nil
}

// Confere se a assinatura do hash foi feita pela chave privada dessa chave pública
func VerificaHash(chavePublicaHex, hashHex, assinaturaHex string) bool {
	pub, err := lePublica(chavePublicaHex)
	if err != nil {
		return false
	}
	h, err := hex.DecodeString(hashHex)
	if err != nil {
		return false
	}
	assinatura, err := hex.DecodeString(assinaturaHex)
	if err != nil {
		return false
	}
	return ecdsa.VerifyASN1(pub, h, assinatura)
}

// Hash do CPF (só os dígitos). A mesma pessoa gera o mesmo hash em qualquer empresa
func HashDocumento(documento string) string {
	var digitos strings.Builder
	for _, r := range documento {
		if r >= '0' && r <= '9' {
			digitos.WriteRune(r)
		}
	}
	return Hash([]byte("vaijunto-documento:" + digitos.String()))
}

// DocumentoValido aceita um CPF com 11 dígitos (pontos e traço são ignorados)
func DocumentoValido(documento string) bool {
	n := 0
	for _, r := range documento {
		switch {
		case r >= '0' && r <= '9':
			n++
		case r == '.' || r == '-' || r == ' ':
		default:
			return false
		}
	}
	return n == 11
}

// Caminho da chave do usuário: <pasta>/<empresa>/<nome>.pem
func CaminhoChaveUsuario(pasta, empresa, nome string) string {
	return filepath.Join(pasta, empresa, nome+".pem")
}
