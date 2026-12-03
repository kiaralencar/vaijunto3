// Package cliente reúne o que os clientes têm em comum. Este arquivo é um cliente
// mínimo do protocolo TCP, usado pelo simulador e pelos testes.
package cliente

import (
	"bufio"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"net"
	"time"

	"vaijunto/internal/blockchain"
	"vaijunto/internal/protocolo"
)

// Quantos blocos o bloqueio vale depois da altura informada na busca
const JanelaValidade = 30

// Tempo máximo de espera por uma resposta do servidor
const timeoutResposta = 60 * time.Second

// Cliente é uma conexão aberta com o servidor de uma empresa
type Cliente struct {
	conn   net.Conn
	leitor *bufio.Reader
	Login  protocolo.LoginResp // Resposta do login (empresa e registro na blockchain)
}

// Conecta no servidor e faz login
func Conecta(endereco, nome, senha string) (*Cliente, error) {
	conn, err := net.DialTimeout("tcp", endereco, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c := &Cliente{conn: conn, leitor: bufio.NewReader(conn)}
	if err := c.Chama(protocolo.Login, protocolo.LoginReq{Nome: nome, Senha: senha}, &c.Login); err != nil {
		conn.Close()
		return nil, fmt.Errorf("login recusado: %v", err)
	}
	return c, nil
}

// ConectaComChave conecta, faz login e, no primeiro acesso, registra o usuário
// na blockchain com a chave e o documento dados
func ConectaComChave(endereco, nome, senha, documento string, chave *ecdsa.PrivateKey) (*Cliente, *Usuario, error) {
	c, err := Conecta(endereco, nome, senha)
	if err != nil {
		return nil, nil, err
	}
	u := &Usuario{Nome: nome, Empresa: c.Login.Empresa, Endereco: c.Login.Endereco, Chave: chave}
	if !c.Login.Registrado {
		t, err := u.Assina(blockchain.TipoRegistro, blockchain.DadosRegistro{
			Nome: nome, Empresa: u.Empresa, Documento: blockchain.HashDocumento(documento),
		})
		if err != nil {
			c.Fecha()
			return nil, nil, err
		}
		var r protocolo.TransacaoResp
		if err := c.Chama(protocolo.Registrar, protocolo.TransacaoReq{Transacao: t}, &r); err != nil {
			c.Fecha()
			return nil, nil, fmt.Errorf("registro recusado: %v", err)
		}
		u.Endereco = r.Endereco
	}
	return c, u, nil
}

// CompraCreditos pede à empresa que emita créditos para o usuário logado
func (c *Cliente) CompraCreditos(valor float64) error {
	return c.Chama(protocolo.ComprarCreditos, protocolo.ComprarCreditosReq{Valor: valor}, nil)
}

// Reserva assina o bloqueio do itinerário (válido até o bloco dado) e pede a reserva
func (c *Cliente) Reserva(u *Usuario, it protocolo.ItinerarioEncontrado, data string, validoAte int) (protocolo.Resposta, error) {
	t, err := u.Assina(blockchain.TipoBloqueio, BloqueioDoItinerario(it, data, validoAte))
	if err != nil {
		return protocolo.Resposta{}, err
	}
	return c.Envia(protocolo.Reservar, protocolo.ReservarReq{Bloqueio: t})
}

// BloqueioDoItinerario monta os dados do bloqueio a partir de um itinerário da busca
func BloqueioDoItinerario(it protocolo.ItinerarioEncontrado, data string, validoAte int) blockchain.DadosBloqueio {
	d := blockchain.DadosBloqueio{Data: data, ValidoAte: validoAte}
	for _, item := range it.Itens {
		d.Itens = append(d.Itens, blockchain.ItemBloqueio{
			Empresa:      item.Empresa,
			CaronaID:     item.CaronaID,
			TrechoInicio: item.TrechoInicio,
			TrechoFim:    item.TrechoFim,
			Origem:       item.Origem,
			Destino:      item.Destino,
			Motorista:    item.Motorista,
			Valor:        blockchain.Centavos(item.Preco),
		})
	}
	return d
}

// Envia um pedido e espera a resposta
func (c *Cliente) Envia(tipo string, dados interface{}) (protocolo.Resposta, error) {
	corpo, err := json.Marshal(dados)
	if err != nil {
		return protocolo.Resposta{}, err
	}
	linha, err := json.Marshal(protocolo.Pedido{Tipo: tipo, Dados: corpo})
	if err != nil {
		return protocolo.Resposta{}, err
	}
	c.conn.SetDeadline(time.Now().Add(timeoutResposta))
	if _, err := c.conn.Write(append(linha, '\n')); err != nil {
		return protocolo.Resposta{}, err
	}
	respLinha, err := c.leitor.ReadString('\n')
	if err != nil {
		return protocolo.Resposta{}, err
	}
	var resp protocolo.Resposta
	if err := json.Unmarshal([]byte(respLinha), &resp); err != nil {
		return protocolo.Resposta{}, err
	}
	return resp, nil
}

// Envia um pedido e decodifica os dados da resposta em "saida"
func (c *Cliente) Chama(tipo string, dados, saida interface{}) error {
	resp, err := c.Envia(tipo, dados)
	if err != nil {
		return err
	}
	if !resp.Ok {
		return fmt.Errorf("%s", resp.Erro)
	}
	if saida != nil {
		return json.Unmarshal(resp.Dados, saida)
	}
	return nil
}

// Fecha a conexão
func (c *Cliente) Fecha() {
	c.conn.Close()
}
