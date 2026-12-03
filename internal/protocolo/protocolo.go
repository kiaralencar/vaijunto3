// Package protocolo define o formato das mensagens trocadas entre cliente e servidor.
// As operações de valor e reputação levam a transação já assinada pelo cliente.
package protocolo

import (
	"encoding/json"

	"vaijunto/internal/blockchain"
)

// Tipos de operação suportados.
const (
	Login                = "LOGIN"
	Registrar            = "REGISTRAR"
	PublicarCarona       = "PUBLICAR_CARONA"
	ListarCaronas        = "LISTAR_CARONAS"
	ConsultarPassageiros = "CONSULTAR_PASSAGEIROS"
	CancelarCarona       = "CANCELAR_CARONA"
	BuscarItinerarios    = "BUSCAR_ITINERARIOS"
	Reservar             = "RESERVAR"
	ListarMinhasReservas = "LISTAR_MINHAS_RESERVAS"
	CancelarReserva      = "CANCELAR_RESERVA"
	EnviarTransacao      = "ENVIAR_TRANSACAO"
	ComprarCreditos      = "COMPRAR_CREDITOS"
	ConsultarSaldo       = "CONSULTAR_SALDO"
	ConsultarReputacao   = "CONSULTAR_REPUTACAO"
)

// Pedido é o envelope de toda mensagem cliente -> servidor.
type Pedido struct {
	Tipo  string          `json:"tipo"`
	ID    string          `json:"id,omitempty"`
	Dados json.RawMessage `json:"dados,omitempty"`
}

// Resposta é o envelope de toda mensagem servidor -> cliente.
type Resposta struct {
	Tipo  string          `json:"tipo"`
	ID    string          `json:"id,omitempty"`
	Ok    bool            `json:"ok"`
	Erro  string          `json:"erro,omitempty"`
	Dados json.RawMessage `json:"dados,omitempty"`
}

// Requisição do login, que solicita nome e senha.
type LoginReq struct {
	Nome  string `json:"nome"`
	Senha string `json:"senha,omitempty"`
}

// Resposta do login, com o endereço se o usuário já estiver na blockchain
type LoginResp struct {
	Empresa    string `json:"empresa"`
	Registrado bool   `json:"registrado"`
	Endereco   string `json:"endereco,omitempty"`
}

// Pedido com uma transação assinada (registro, liberação, avaliação...)
type TransacaoReq struct {
	Transacao blockchain.Transacao `json:"transacao"`
}

// Bloco em que a transação entrou
type TransacaoResp struct {
	Bloco    int    `json:"bloco"`
	Endereco string `json:"endereco,omitempty"`
}

// Requisição da publicação de uma carona feita por um motorista.
type PublicarCaronaReq struct {
	Rota              []string  `json:"rota"`
	Data              string    `json:"data"`
	PrecoPorTrecho    []float64 `json:"preco_por_trecho"`
	AssentosPorTrecho []int     `json:"assentos_por_trecho"`
}

// Resposta da publicação de uma carona, que retorna o ID da carona criada.
type PublicarCaronaResp struct {
	CaronaID string `json:"carona_id"`
}

// Detalhes de uma carona
type CaronaResumo struct {
	ID             string    `json:"id"`
	Empresa        string    `json:"empresa"`
	Motorista      string    `json:"motorista,omitempty"`
	Rota           []string  `json:"rota"`
	Data           string    `json:"data"`
	PrecoPorTrecho []float64 `json:"preco_por_trecho"`
	AssentosLivres []int     `json:"assentos_livres"`
}

// Listagem de caronas disponíveis
type ListarCaronasResp struct {
	Caronas []CaronaResumo `json:"caronas"`
}

// Requisição para cancelar uma carona, com a transação assinada pelo motorista
type CancelarCaronaReq struct {
	CaronaID  string               `json:"carona_id"`
	Transacao blockchain.Transacao `json:"transacao"`
}

// Requisição para consultar passageiros de uma carona de acordo com o ID
type ConsultarPassageirosReq struct {
	CaronaID string `json:"carona_id"`
}

// Passageiro de uma carona, o trecho e o pagamento dele na blockchain
type PassageiroTrecho struct {
	Passageiro   string `json:"passageiro"`
	TrechoInicio int    `json:"trecho_inicio"`
	TrechoFim    int    `json:"trecho_fim"`
	Endereco     string `json:"endereco,omitempty"`
	Bloqueio     string `json:"bloqueio,omitempty"`
	Situacao     string `json:"situacao,omitempty"` // aberto, liberado ou cancelado
}

// Resposta da consulta de passageiros, mostrando também seus respectivos trechos
type ConsultarPassageirosResp struct {
	Passageiros []PassageiroTrecho `json:"passageiros"`
}

// Trecho de itinerário. Motorista é o endereço de quem recebe; nome e reputação
// são só pra exibição
type ItemPedido struct {
	Empresa       string                      `json:"empresa,omitempty"`
	CaronaID      string                      `json:"carona_id"`
	TrechoInicio  int                         `json:"trecho_inicio"`
	TrechoFim     int                         `json:"trecho_fim"`
	Origem        string                      `json:"origem,omitempty"`
	Destino       string                      `json:"destino,omitempty"`
	Preco         float64                     `json:"preco,omitempty"`
	Motorista     string                      `json:"motorista,omitempty"`
	Data          string                      `json:"data,omitempty"`
	MotoristaNome string                      `json:"motorista_nome,omitempty"`
	Reputacao     *blockchain.ResumoReputacao `json:"reputacao,omitempty"`
}

// O pedido de reserva é o BLOQUEIO assinado pelo passageiro
type ReservarReq struct {
	Bloqueio blockchain.Transacao `json:"bloqueio"`
}

// A resposta da reserva indica o ID gerado e o bloqueio do pagamento
type ReservarResp struct {
	ReservaID string `json:"reserva_id"`
	Bloqueio  string `json:"bloqueio"`
}

// ReservaResumo é usado na listagem de reservas do usuário
type ReservaResumo struct {
	ID       string       `json:"id"`
	Itens    []ItemPedido `json:"itens"`
	Bloqueio string       `json:"bloqueio"`
	Situacao string       `json:"situacao"` // Situação do pagamento na blockchain
	Total    int64        `json:"total"`    // Centavos
}

// Exibe todas as reservas ativas do passageiro
type ListarMinhasReservasResp struct {
	Reservas []ReservaResumo `json:"reservas"`
}

// Requisição para cancelar uma reserva, com a transação assinada pelo passageiro
type CancelarReservaReq struct {
	ReservaID string               `json:"reserva_id"`
	Transacao blockchain.Transacao `json:"transacao"`
}

// Requisição para a busca de itinerários .
type BuscarItinerariosReq struct {
	Origem  string `json:"origem"`
	Destino string `json:"destino"`
	Data    string `json:"data"`
}

// Lista de itens que compõem um itinerário encontrado.
type ItinerarioEncontrado struct {
	Itens []ItemPedido `json:"itens"`
	Preco float64      `json:"preco"`
}

// Resposta da busca de itinerários, que retorna uma lista de itinerários encontrados.
type BuscarItinerariosResp struct {
	Itinerarios []ItinerarioEncontrado `json:"itinerarios"`
	Altura      int                    `json:"altura"` // Altura da cadeia, base pra validade do bloqueio
}

// Compra de créditos (valor em reais)
type ComprarCreditosReq struct {
	Valor float64 `json:"valor"`
}

// Saldo do usuário na blockchain, em centavos
type SaldoResp struct {
	Endereco  string `json:"endereco"`
	Livre     int64  `json:"livre"`
	Bloqueado int64  `json:"bloqueado"`
}

// Consulta da reputação de um usuário: "nome@empresa" ou o endereço
type ConsultarReputacaoReq struct {
	Usuario string `json:"usuario"`
}

// Uma ocorrência da reputação, pronta para exibir
type OcorrenciaResumo struct {
	Tipo    string `json:"tipo"`
	Nota    int    `json:"nota,omitempty"`
	Autor   string `json:"autor"`
	Detalhe string `json:"detalhe,omitempty"`
	Bloco   int    `json:"bloco"`
	Horario string `json:"horario"`
}

// Reputação de um usuário, calculada a partir da blockchain
type ReputacaoResp struct {
	Usuario     string                     `json:"usuario"`
	Endereco    string                     `json:"endereco"`
	Resumo      blockchain.ResumoReputacao `json:"resumo"`
	Ocorrencias []OcorrenciaResumo         `json:"ocorrencias"`
}
