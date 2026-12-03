// Transações do ledger. O ID é o hash do conteúdo e a assinatura é feita sobre o
// ID, então qualquer alteração invalida a transação.
package blockchain

import (
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Tipos de transação
const (
	TipoRegistro           = "REGISTRO"            // Liga um endereço a um nome, uma empresa e uma pessoa (CPF em hash)
	TipoDeposito           = "DEPOSITO"            // A empresa emite créditos para um usuário seu (compra de créditos)
	TipoBloqueio           = "BLOQUEIO"            // O passageiro compromete os créditos de um itinerário
	TipoLiberacao          = "LIBERACAO"           // Viagem concluída: paga todos os motoristas do itinerário
	TipoCancelamento       = "CANCELAMENTO"        // O passageiro cancela: a rede calcula a devolução
	TipoCancelamentoCarona = "CANCELAMENTO_CARONA" // O motorista cancela a carona: devolução integral aos passageiros
	TipoAvaliacao          = "AVALIACAO"           // Nota de 1 a 5 após uma viagem concluída
	TipoAusencia           = "AUSENCIA"            // O motorista registra que o passageiro não embarcou
	TipoDenuncia           = "DENUNCIA"            // Denúncia entre participantes de uma mesma reserva
)

// Transacao é uma operação assinada por quem a originou
type Transacao struct {
	ID           string          `json:"id"`
	Tipo         string          `json:"tipo"`
	ChavePublica string          `json:"chave_publica"` // Chave pública do autor
	Timestamp    int64           `json:"timestamp"`     // Milissegundos, definido pelo autor (só torna o ID único)
	Dados        json.RawMessage `json:"dados"`
	Assinatura   string          `json:"assinatura"`             // Assinatura do autor sobre o ID
	Coassinatura string          `json:"coassinatura,omitempty"` // REGISTRO: assinatura da empresa sobre o ID
}

// ---------- Dados de cada tipo ----------

// Dados do registro (o CPF vai só como hash)
type DadosRegistro struct {
	Nome      string `json:"nome"`
	Empresa   string `json:"empresa"`
	Documento string `json:"documento"`
}

// Créditos emitidos pela empresa para um usuário dela
type DadosDeposito struct {
	Destino string `json:"destino"` // Endereço do usuário
	Valor   int64  `json:"valor"`   // Em centavos
}

// ItemBloqueio é um trecho do itinerário, com o motorista que vai recebê-lo
type ItemBloqueio struct {
	Empresa      string `json:"empresa"`
	CaronaID     string `json:"carona_id"`
	TrechoInicio int    `json:"trecho_inicio"`
	TrechoFim    int    `json:"trecho_fim"`
	Origem       string `json:"origem"`
	Destino      string `json:"destino"`
	Motorista    string `json:"motorista"` // Endereço do motorista
	Valor        int64  `json:"valor"`     // Em centavos
}

// Pagamento do itinerário inteiro, comprometido na reserva
type DadosBloqueio struct {
	Data      string         `json:"data"` // Data da viagem (DD/MM/AAAA)
	Itens     []ItemBloqueio `json:"itens"`
	ValidoAte int            `json:"valido_ate"` // Último bloco em que o bloqueio ainda pode entrar
}

// DadosReferencia aponta para um bloqueio (LIBERACAO, CANCELAMENTO, AUSENCIA)
type DadosReferencia struct {
	Bloqueio string `json:"bloqueio"` // ID da transação de BLOQUEIO
}

// Cancelamento de uma carona pelo motorista
type DadosCancelamentoCarona struct {
	CaronaID string `json:"carona_id"`
	Data     string `json:"data"` // Data da carona (DD/MM/AAAA)
}

// Nota de 1 a 5 para outro participante da mesma viagem
type DadosAvaliacao struct {
	Bloqueio   string `json:"bloqueio"`
	Avaliado   string `json:"avaliado"` // Endereço
	Nota       int    `json:"nota"`
	Comentario string `json:"comentario,omitempty"`
}

// Denúncia contra outro participante da mesma reserva
type DadosDenuncia struct {
	Bloqueio   string `json:"bloqueio"`
	Denunciado string `json:"denunciado"` // Endereço
	Motivo     string `json:"motivo"`
}

// ---------- Criação, assinatura e verificação ----------

// Conteúdo usado no hash (tudo menos as assinaturas)
func (t *Transacao) conteudo() []byte {
	c := struct {
		Tipo         string          `json:"tipo"`
		ChavePublica string          `json:"chave_publica"`
		Timestamp    int64           `json:"timestamp"`
		Dados        json.RawMessage `json:"dados"`
	}{t.Tipo, t.ChavePublica, t.Timestamp, t.Dados}
	b, _ := json.Marshal(c)
	return b
}

// CalculaID devolve o hash do conteúdo da transação
func (t *Transacao) CalculaID() string {
	return Hash(t.conteudo())
}

// NovaTransacao monta e assina uma transação com a chave do autor
func NovaTransacao(chave *ecdsa.PrivateKey, tipo string, dados interface{}) (Transacao, error) {
	corpo, err := json.Marshal(dados)
	if err != nil {
		return Transacao{}, err
	}
	t := Transacao{
		Tipo:         tipo,
		ChavePublica: ChavePublicaHex(&chave.PublicKey),
		Timestamp:    time.Now().UnixMilli(),
		Dados:        corpo,
	}
	t.ID = t.CalculaID()
	t.Assinatura, err = AssinaHash(chave, t.ID)
	return t, err
}

// Assinatura da empresa no REGISTRO (confirma que conferiu o documento)
func (t *Transacao) Coassina(chaveEmpresa *ecdsa.PrivateKey) error {
	assinatura, err := AssinaHash(chaveEmpresa, t.ID)
	if err != nil {
		return err
	}
	t.Coassinatura = assinatura
	return nil
}

// Autor devolve o endereço de quem assinou a transação
func (t *Transacao) Autor() string {
	return Endereco(t.ChavePublica)
}

// Confere se o ID bate com o conteúdo e se a assinatura é do autor
func (t *Transacao) Verifica() error {
	if t.ID != t.CalculaID() {
		return errors.New("ID nao corresponde ao conteudo (transacao alterada)")
	}
	if !VerificaHash(t.ChavePublica, t.ID, t.Assinatura) {
		return errors.New("assinatura invalida: a transacao nao foi assinada pelo autor")
	}
	return nil
}

// LeDados decodifica os dados da transação na struct do tipo
func (t *Transacao) LeDados(v interface{}) error {
	if err := json.Unmarshal(t.Dados, v); err != nil {
		return fmt.Errorf("dados invalidos para %s: %v", t.Tipo, err)
	}
	return nil
}
