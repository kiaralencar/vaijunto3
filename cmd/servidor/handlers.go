// Operações do protocolo TCP entre o cliente e o servidor da empresa. As de valor
// e reputação chegam com a transação já assinada pelo cliente.
package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"vaijunto/internal/blockchain"
	"vaijunto/internal/dominio"
	"vaijunto/internal/protocolo"
)

// processaLinha decodifica uma linha no envelope Pedido e
// despacha para o handler certo pelo campo Tipo.
func processaLinha(linha string, s *Servidor, sessao *Sessao) protocolo.Resposta {
	var pedido protocolo.Pedido
	if err := json.Unmarshal([]byte(linha), &pedido); err != nil {
		// Mensagem malformada: responde com erro e não derruba a conexão nem o servidor.
		return protocolo.Resposta{Ok: false, Erro: "mensagem malformada: " + err.Error()}
	}

	switch pedido.Tipo {
	case protocolo.Login:
		return trataLogin(pedido, s, sessao)
	case protocolo.Registrar:
		return trataRegistrar(pedido, s, sessao)
	case protocolo.PublicarCarona:
		return trataPublicarCarona(pedido, s, sessao)
	case protocolo.ListarCaronas:
		return trataListarCaronas(pedido, s)
	case protocolo.Reservar:
		return trataReservar(pedido, s, sessao)
	case protocolo.CancelarReserva:
		return trataCancelarReserva(pedido, s, sessao)
	case protocolo.ListarMinhasReservas:
		return trataListarMinhasReservas(pedido, s, sessao)
	case protocolo.CancelarCarona:
		return trataCancelarCarona(pedido, s, sessao)
	case protocolo.ConsultarPassageiros:
		return trataConsultarPassageiros(pedido, s, sessao)
	case protocolo.BuscarItinerarios:
		return trataBuscarItinerarios(pedido, s)
	case protocolo.EnviarTransacao:
		return trataEnviarTransacao(pedido, s, sessao)
	case protocolo.ComprarCreditos:
		return trataComprarCreditos(pedido, s, sessao)
	case protocolo.ConsultarSaldo:
		return trataConsultarSaldo(pedido, s, sessao)
	case protocolo.ConsultarReputacao:
		return trataConsultarReputacao(pedido, s)
	default:
		return erro(pedido, "tipo de operacao desconhecido: "+pedido.Tipo)
	}
}

// Monta uma resposta de erro para o pedido dado
func erro(pedido protocolo.Pedido, msg string) protocolo.Resposta {
	return protocolo.Resposta{Tipo: pedido.Tipo, ID: pedido.ID, Ok: false, Erro: msg}
}

// Monta uma resposta de sucesso para o pedido dado
func ok(pedido protocolo.Pedido, dados interface{}) protocolo.Resposta {
	b, err := json.Marshal(dados)
	if err != nil {
		return erro(pedido, "erro interno ao montar resposta: "+err.Error())
	}
	return protocolo.Resposta{Tipo: pedido.Tipo, ID: pedido.ID, Ok: true, Dados: b}
}

// exigeLogin é usado pelos handlers que precisam saber quem está pedindo.
func exigeLogin(pedido protocolo.Pedido, sessao *Sessao) (protocolo.Resposta, bool) {
	if sessao.Nome == "" {
		return erro(pedido, "faca login primeiro"), false
	}
	return protocolo.Resposta{}, true
}

// exigeRegistro: além do login, o usuário precisa estar registrado na blockchain
func exigeRegistro(pedido protocolo.Pedido, sessao *Sessao) (protocolo.Resposta, bool) {
	if resp, apto := exigeLogin(pedido, sessao); !apto {
		return resp, false
	}
	if sessao.Endereco == "" {
		return erro(pedido, "usuario ainda nao registrado na blockchain"), false
	}
	return protocolo.Resposta{}, true
}

// Confere se a transação foi assinada pelo usuário logado e se o tipo é aceito
func assinadaPeloUsuario(t blockchain.Transacao, sessao *Sessao, tipos ...string) error {
	if err := t.Verifica(); err != nil {
		return err
	}
	if t.Autor() != sessao.Endereco {
		return fmt.Errorf("a transacao deve ser assinada pelo proprio usuario")
	}
	for _, tipo := range tipos {
		if t.Tipo == tipo {
			return nil
		}
	}
	return fmt.Errorf("tipo de transacao nao aceito nesta operacao: %s", t.Tipo)
}

// Trata o pedido de login, criando a senha se for a primeira vez que o nome é
// usado, e informa se o usuário já está registrado na blockchain
func trataLogin(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	var req protocolo.LoginReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil || req.Nome == "" {
		return erro(pedido, "nome invalido")
	}
	if strings.ContainsAny(req.Nome, "/@") {
		return erro(pedido, "o nome nao pode conter / nem @")
	}
	if err := s.estado.Autentica(req.Nome, req.Senha); err != nil {
		return erro(pedido, err.Error())
	}
	sessao.Nome = req.Nome
	sessao.Endereco = ""
	s.no.Consulta(func(e *blockchain.Estado) {
		sessao.Endereco, _ = e.EnderecoDe(s.cfg.Empresa, req.Nome)
	})
	return ok(pedido, protocolo.LoginResp{Empresa: s.cfg.Empresa, Registrado: sessao.Endereco != "", Endereco: sessao.Endereco})
}

// Trata o registro na blockchain: confere o nome, coassina pela empresa e envia à rede
func trataRegistrar(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeLogin(pedido, sessao); !apto {
		return resp
	}
	if sessao.Endereco != "" {
		return erro(pedido, "usuario ja registrado")
	}
	var req protocolo.TransacaoReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil {
		return erro(pedido, "dados invalidos")
	}
	t := req.Transacao
	var d blockchain.DadosRegistro
	if t.Tipo != blockchain.TipoRegistro || t.LeDados(&d) != nil || t.Verifica() != nil {
		return erro(pedido, "transacao de registro invalida")
	}
	if d.Nome != sessao.Nome || d.Empresa != s.cfg.Empresa {
		return erro(pedido, "o registro deve ter o nome do usuario logado e esta empresa")
	}
	if err := t.Coassina(s.chave); err != nil {
		return erro(pedido, "erro ao coassinar: "+err.Error())
	}
	bloco, err := s.no.SubmeteEAguarda(t, esperaTransacao)
	if err != nil {
		return erro(pedido, err.Error())
	}
	sessao.Endereco = t.Autor()
	return ok(pedido, protocolo.TransacaoResp{Bloco: bloco, Endereco: sessao.Endereco})
}

// Trata o pedido de publicar uma nova carona, criando a carona no estado.
func trataPublicarCarona(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeRegistro(pedido, sessao); !apto {
		return resp
	}
	var req protocolo.PublicarCaronaReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil {
		return erro(pedido, "dados invalidos")
	}
	if len(req.Rota) < 2 {
		return erro(pedido, "rota precisa de pelo menos duas cidades")
	}
	numTrechos := len(req.Rota) - 1
	if len(req.PrecoPorTrecho) != numTrechos || len(req.AssentosPorTrecho) != numTrechos {
		return erro(pedido, "preco_por_trecho e assentos_por_trecho devem ter um item por trecho")
	}
	for _, p := range req.PrecoPorTrecho {
		if p <= 0 {
			return erro(pedido, "o preco de cada trecho deve ser positivo")
		}
	}

	c := s.estado.PublicarCarona(sessao.Nome, sessao.Endereco, req.Rota, req.Data, req.PrecoPorTrecho, req.AssentosPorTrecho)
	return ok(pedido, protocolo.PublicarCaronaResp{CaronaID: c.ID})
}

// Trata o pedido de listar as caronas ativas de todo o consórcio, retornando um resumo de cada uma.
func trataListarCaronas(pedido protocolo.Pedido, s *Servidor) protocolo.Resposta {
	caronas := s.caronasDoConsorcio("")
	lista := make([]dominio.Carona, len(caronas))
	empresaDe := make(map[string]string, len(caronas))
	for i, c := range caronas {
		lista[i] = c.Carona
		empresaDe[c.ID] = c.Empresa
	}
	ordenaCaronas(lista)

	resumos := make([]protocolo.CaronaResumo, 0, len(lista))
	s.no.Consulta(func(e *blockchain.Estado) {
		for _, c := range lista {
			resumos = append(resumos, protocolo.CaronaResumo{
				ID:             c.ID,
				Empresa:        empresaDe[c.ID],
				Motorista:      e.NomeDe(c.MotoristaEndereco),
				Rota:           c.Rota,
				Data:           c.Data,
				PrecoPorTrecho: c.PrecoPorTrecho,
				AssentosLivres: c.AssentosLivres,
			})
		}
	})
	return ok(pedido, protocolo.ListarCaronasResp{Caronas: resumos})
}

// Trata o pedido de cancelar uma carona (transação assinada pelo motorista)
func trataCancelarCarona(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeRegistro(pedido, sessao); !apto {
		return resp
	}
	var req protocolo.CancelarCaronaReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil {
		return erro(pedido, "dados invalidos")
	}
	if err := assinadaPeloUsuario(req.Transacao, sessao, blockchain.TipoCancelamentoCarona); err != nil {
		return erro(pedido, err.Error())
	}
	if err := s.CancelarCarona(sessao.Nome, sessao.Endereco, req.CaronaID, req.Transacao); err != nil {
		return erro(pedido, err.Error())
	}
	return ok(pedido, struct{}{})
}

// Trata o pedido de consultar passageiros de uma carona, com a situação do pagamento de cada um
func trataConsultarPassageiros(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeLogin(pedido, sessao); !apto {
		return resp
	}
	var req protocolo.ConsultarPassageirosReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil {
		return erro(pedido, "dados invalidos")
	}
	passageiros, err := s.estado.ConsultarPassageiros(sessao.Nome, req.CaronaID)
	if err != nil {
		return erro(pedido, err.Error())
	}
	lista := make([]protocolo.PassageiroTrecho, 0, len(passageiros))
	s.no.Consulta(func(e *blockchain.Estado) {
		for _, p := range passageiros {
			item := protocolo.PassageiroTrecho{
				Passageiro:   p.Passageiro,
				TrechoInicio: p.TrechoInicio,
				TrechoFim:    p.TrechoFim,
				Bloqueio:     p.Bloqueio,
			}
			if b, ok := e.Bloqueios[p.Bloqueio]; ok {
				item.Endereco = b.Passageiro
				item.Situacao = b.Situacao
			}
			lista = append(lista, item)
		}
	})
	return ok(pedido, protocolo.ConsultarPassageirosResp{Passageiros: lista})
}

// Trata o pedido de buscar itinerários, com nome e reputação de cada motorista
func trataBuscarItinerarios(pedido protocolo.Pedido, s *Servidor) protocolo.Resposta {
	var req protocolo.BuscarItinerariosReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil {
		return erro(pedido, "dados invalidos")
	}
	if req.Origem == "" || req.Destino == "" || req.Data == "" {
		return erro(pedido, "origem, destino e data sao obrigatorios")
	}

	encontrados := BuscarItinerarios(s.caronasDoConsorcio(req.Data), req.Origem, req.Destino)
	itinerarios := make([]protocolo.ItinerarioEncontrado, 0, len(encontrados))
	s.no.Consulta(func(e *blockchain.Estado) {
		for _, it := range encontrados {
			itens := paraItensPedido(it.itens)
			for i := range itens {
				itens[i].MotoristaNome = e.NomeDe(itens[i].Motorista)
				if _, resumo, ok := e.Reputacao(itens[i].Motorista); ok {
					itens[i].Reputacao = &resumo
				}
			}
			itinerarios = append(itinerarios, protocolo.ItinerarioEncontrado{Itens: itens, Preco: it.preco})
		}
	})
	return ok(pedido, protocolo.BuscarItinerariosResp{Itinerarios: itinerarios, Altura: s.no.Resumo().Altura})
}

// Trata o pedido de reserva: o pedido é o BLOQUEIO assinado pelo passageiro
func trataReservar(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeRegistro(pedido, sessao); !apto {
		return resp
	}
	var req protocolo.ReservarReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil {
		return erro(pedido, "dados invalidos")
	}
	t := req.Bloqueio
	if err := assinadaPeloUsuario(t, sessao, blockchain.TipoBloqueio); err != nil {
		return erro(pedido, err.Error())
	}
	var d blockchain.DadosBloqueio
	if err := t.LeDados(&d); err != nil || len(d.Itens) == 0 {
		return erro(pedido, "itens invalidos")
	}

	itens := make([]dominio.ItemReserva, len(d.Itens))
	for i, it := range d.Itens {
		itens[i] = dominio.ItemReserva{
			Empresa:      it.Empresa,
			CaronaID:     it.CaronaID,
			TrechoInicio: it.TrechoInicio,
			TrechoFim:    it.TrechoFim,
			Preco:        float64(it.Valor) / 100,
			Motorista:    it.Motorista,
			Data:         d.Data,
		}
	}

	r, err := s.Reservar(sessao.Nome, itens, t, d.ValidoAte)
	if err != nil {
		return erro(pedido, err.Error())
	}
	return ok(pedido, protocolo.ReservarResp{ReservaID: r.ID, Bloqueio: r.Bloqueio})
}

// Trata o pedido de cancelar uma reserva (transação assinada pelo passageiro)
func trataCancelarReserva(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeRegistro(pedido, sessao); !apto {
		return resp
	}
	var req protocolo.CancelarReservaReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil {
		return erro(pedido, "dados invalidos")
	}
	if err := assinadaPeloUsuario(req.Transacao, sessao, blockchain.TipoCancelamento); err != nil {
		return erro(pedido, err.Error())
	}
	if err := s.CancelarReserva(sessao.Nome, sessao.Endereco, req.ReservaID, req.Transacao); err != nil {
		return erro(pedido, err.Error())
	}
	return ok(pedido, struct{}{})
}

// Trata o pedido de listar as reservas do passageiro, com a situação do pagamento
func trataListarMinhasReservas(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeLogin(pedido, sessao); !apto {
		return resp
	}
	reservas := s.estado.ListarReservas(sessao.Nome)
	resumos := make([]protocolo.ReservaResumo, 0, len(reservas))
	s.no.Consulta(func(e *blockchain.Estado) {
		for _, r := range reservas {
			resumo := protocolo.ReservaResumo{ID: r.ID, Itens: paraItensPedido(r.Itens), Bloqueio: r.Bloqueio}
			for i := range resumo.Itens {
				resumo.Itens[i].MotoristaNome = e.NomeDe(resumo.Itens[i].Motorista)
			}
			if b, ok := e.Bloqueios[r.Bloqueio]; ok {
				resumo.Situacao = b.Situacao
				resumo.Total = b.Total
			}
			resumos = append(resumos, resumo)
		}
	})
	return ok(pedido, protocolo.ListarMinhasReservasResp{Reservas: resumos})
}

// Trata liberação, avaliação, ausência e denúncia (transações assinadas pelo usuário)
func trataEnviarTransacao(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeRegistro(pedido, sessao); !apto {
		return resp
	}
	var req protocolo.TransacaoReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil {
		return erro(pedido, "dados invalidos")
	}
	err := assinadaPeloUsuario(req.Transacao, sessao, blockchain.TipoLiberacao, blockchain.TipoAvaliacao,
		blockchain.TipoAusencia, blockchain.TipoDenuncia)
	if err != nil {
		return erro(pedido, err.Error())
	}
	bloco, err := s.no.SubmeteEAguarda(req.Transacao, esperaTransacao)
	if err != nil {
		return erro(pedido, err.Error())
	}
	return ok(pedido, protocolo.TransacaoResp{Bloco: bloco})
}

// Trata a compra de créditos: a empresa emite um DEPOSITO assinado por ela
func trataComprarCreditos(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeRegistro(pedido, sessao); !apto {
		return resp
	}
	var req protocolo.ComprarCreditosReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil {
		return erro(pedido, "dados invalidos")
	}
	valor := blockchain.Centavos(req.Valor)
	if valor <= 0 {
		return erro(pedido, "valor deve ser positivo")
	}
	t, err := blockchain.NovaTransacao(s.chave, blockchain.TipoDeposito, blockchain.DadosDeposito{Destino: sessao.Endereco, Valor: valor})
	if err != nil {
		return erro(pedido, err.Error())
	}
	bloco, err := s.no.SubmeteEAguarda(t, esperaTransacao)
	if err != nil {
		return erro(pedido, err.Error())
	}
	return ok(pedido, protocolo.TransacaoResp{Bloco: bloco})
}

// Trata a consulta de saldo: créditos livres e comprometidos em reservas
func trataConsultarSaldo(pedido protocolo.Pedido, s *Servidor, sessao *Sessao) protocolo.Resposta {
	if resp, apto := exigeRegistro(pedido, sessao); !apto {
		return resp
	}
	resp := protocolo.SaldoResp{Endereco: sessao.Endereco}
	s.no.Consulta(func(e *blockchain.Estado) {
		resp.Livre = e.Saldos[sessao.Endereco]
		resp.Bloqueado = e.Bloqueado(sessao.Endereco)
	})
	return ok(pedido, resp)
}

// Trata a consulta de reputação de qualquer usuário (nome@empresa ou endereço)
func trataConsultarReputacao(pedido protocolo.Pedido, s *Servidor) protocolo.Resposta {
	var req protocolo.ConsultarReputacaoReq
	if err := json.Unmarshal(pedido.Dados, &req); err != nil || req.Usuario == "" {
		return erro(pedido, "informe nome@empresa ou o endereco")
	}
	var resp protocolo.ReputacaoResp
	encontrado := false
	s.no.Consulta(func(e *blockchain.Estado) {
		endereco := req.Usuario
		if nome, empresa, temArroba := strings.Cut(req.Usuario, "@"); temArroba {
			endereco, _ = e.EnderecoDe(empresa, nome)
		}
		pessoa, resumo, ok := e.Reputacao(endereco)
		if !ok {
			return
		}
		encontrado = true
		resp = protocolo.ReputacaoResp{Usuario: e.NomeDe(endereco), Endereco: endereco, Resumo: resumo}
		for _, o := range pessoa.Ocorrencias {
			resp.Ocorrencias = append(resp.Ocorrencias, protocolo.OcorrenciaResumo{
				Tipo:    o.Tipo,
				Nota:    o.Nota,
				Autor:   e.NomeDe(o.Autor),
				Detalhe: o.Detalhe,
				Bloco:   o.Bloco,
				Horario: blockchain.FormataHorario(o.Timestamp),
			})
		}
	})
	if !encontrado {
		return erro(pedido, "usuario nao encontrado na blockchain")
	}
	return ok(pedido, resp)
}

// Converte os itens do domínio para o formato do protocolo
func paraItensPedido(itens []dominio.ItemReserva) []protocolo.ItemPedido {
	lista := make([]protocolo.ItemPedido, len(itens))
	for i, it := range itens {
		lista[i] = protocolo.ItemPedido{
			Empresa:      it.Empresa,
			CaronaID:     it.CaronaID,
			TrechoInicio: it.TrechoInicio,
			TrechoFim:    it.TrechoFim,
			Origem:       it.Origem,
			Destino:      it.Destino,
			Preco:        it.Preco,
			Motorista:    it.Motorista,
			Data:         it.Data,
		}
	}
	return lista
}
