// Blocos e bloco gênese. O hash do bloco cobre o cabeçalho e os IDs das
// transações, e o validador assina esse hash. O gênese sai do genesis.json
// (lista de empresas e chaves), igual em todos os nós.
package blockchain

import (
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Bloco é uma página do livro-razão
type Bloco struct {
	Indice       int         `json:"indice"`
	Timestamp    int64       `json:"timestamp"` // Milissegundos
	HashAnterior string      `json:"hash_anterior"`
	Transacoes   []Transacao `json:"transacoes"`
	Validador    string      `json:"validador"` // Empresa que assinou o bloco
	Hash         string      `json:"hash"`
	Assinatura   string      `json:"assinatura"` // Assinatura do validador sobre o hash
}

// Hash do cabeçalho do bloco, incluindo os IDs das transações
func (b *Bloco) CalculaHash() string {
	ids := make([]string, len(b.Transacoes))
	for i, t := range b.Transacoes {
		ids[i] = t.ID
	}
	cabecalho := struct {
		Indice       int      `json:"indice"`
		Timestamp    int64    `json:"timestamp"`
		HashAnterior string   `json:"hash_anterior"`
		Transacoes   []string `json:"transacoes"`
		Validador    string   `json:"validador"`
	}{b.Indice, b.Timestamp, b.HashAnterior, ids, b.Validador}
	dados, _ := json.Marshal(cabecalho)
	return Hash(dados)
}

// Monta o próximo bloco, calcula o hash e assina
func NovoBloco(anterior Bloco, transacoes []Transacao, validador string, chave *ecdsa.PrivateKey, timestamp int64) (Bloco, error) {
	b := Bloco{
		Indice:       anterior.Indice + 1,
		Timestamp:    timestamp,
		HashAnterior: anterior.Hash,
		Transacoes:   transacoes,
		Validador:    validador,
	}
	if err := b.Sela(chave); err != nil {
		return Bloco{}, err
	}
	return b, nil
}

// Confere só o conteúdo do bloco (transações e hash), sem olhar o resto da cadeia
func (b *Bloco) VerificaIntegridade() error {
	for _, t := range b.Transacoes {
		if err := t.Verifica(); err != nil {
			return &ErroBloco{Indice: b.Indice, Motivo: fmt.Errorf("transacao %s: %v", Abrevia(t.ID), err)}
		}
	}
	if b.Hash != b.CalculaHash() {
		return &ErroBloco{Indice: b.Indice, Motivo: errors.New("hash nao corresponde ao conteudo (bloco adulterado)")}
	}
	return nil
}

// Sela recalcula o hash e assina o bloco com a chave do validador
func (b *Bloco) Sela(chave *ecdsa.PrivateKey) error {
	b.Hash = b.CalculaHash()
	assinatura, err := AssinaHash(chave, b.Hash)
	if err != nil {
		return err
	}
	b.Assinatura = assinatura
	return nil
}

// ---------- Gênese ----------

// Autoridade é uma empresa autorizada a assinar blocos
type Autoridade struct {
	ID           string `json:"id"`
	ChavePublica string `json:"chave_publica"`
}

// Genesis é a configuração do consórcio, igual em todos os nós
type Genesis struct {
	Consorcio   string       `json:"consorcio"`
	Timestamp   int64        `json:"timestamp"`
	Autoridades []Autoridade `json:"autoridades"`
}

// CarregaGenesis lê e confere o arquivo de configuração do consórcio
func CarregaGenesis(caminho string) (*Genesis, error) {
	dados, err := os.ReadFile(caminho)
	if err != nil {
		return nil, err
	}
	var g Genesis
	if err := json.Unmarshal(dados, &g); err != nil {
		return nil, fmt.Errorf("%s: %v", caminho, err)
	}
	if len(g.Autoridades) == 0 {
		return nil, errors.New("o genesis precisa de pelo menos uma empresa")
	}
	vistas := make(map[string]bool)
	for _, a := range g.Autoridades {
		if a.ID == "" || vistas[a.ID] {
			return nil, fmt.Errorf("empresa vazia ou repetida no genesis: %q", a.ID)
		}
		if _, err := lePublica(a.ChavePublica); err != nil {
			return nil, fmt.Errorf("chave da empresa %s: %v", a.ID, err)
		}
		vistas[a.ID] = true
	}
	return &g, nil
}

// Hash da configuração, usado como hash anterior do bloco gênese
func (g *Genesis) Hash() string {
	dados, _ := json.Marshal(g)
	return Hash(dados)
}

// Bloco devolve o bloco gênese (índice 0)
func (g *Genesis) Bloco() Bloco {
	b := Bloco{Indice: 0, Timestamp: g.Timestamp, HashAnterior: g.Hash(), Transacoes: []Transacao{}}
	b.Hash = b.CalculaHash()
	return b
}

// Autoridade devolve a empresa com o ID dado
func (g *Genesis) Autoridade(id string) (Autoridade, bool) {
	for _, a := range g.Autoridades {
		if a.ID == id {
			return a, true
		}
	}
	return Autoridade{}, false
}

// posicao devolve a posição da empresa na lista do gênese (-1 se não existir)
func (g *Genesis) posicao(id string) int {
	for i, a := range g.Autoridades {
		if a.ID == id {
			return i
		}
	}
	return -1
}
