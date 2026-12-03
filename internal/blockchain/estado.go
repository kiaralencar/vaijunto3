// Estado do ledger e regras de negócio. O estado (saldos, usuários, bloqueios e
// reputação) não é guardado: é recalculado aplicando as transações de todos os
// blocos em ordem. Todos os nós aplicam as mesmas regras e chegam ao mesmo
// resultado. Cada regra confere tudo antes de alterar o estado.
package blockchain

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Situações de um bloqueio de pagamento
const (
	Aberto    = "aberto"    // Créditos comprometidos, aguardando a viagem
	Liberado  = "liberado"  // Viagem concluída: os motoristas receberam
	Cancelado = "cancelado" // Reserva cancelada: a rede devolveu os créditos
)

// Tipos de ocorrência na reputação
const (
	OcorrenciaAvaliacao          = "avaliacao"
	OcorrenciaAusencia           = "ausencia"
	OcorrenciaCancelamentoTardio = "cancelamento_tardio"
	OcorrenciaCaronaCancelada    = "carona_cancelada"
	OcorrenciaDenuncia           = "denuncia"
)

// Limites de valor e de texto
const (
	maxDeposito = 1_000_000 // R$ 10.000,00 por depósito
	maxJanela   = 100       // Validade máxima de um bloqueio, em blocos
	maxItens    = 20
	maxTexto    = 200
)

// Fuso usado para saber "que dia é" um bloco (as caronas só têm data)
var fusoConsorcio = time.FixedZone("BRT", -3*60*60)

// Usuario é um endereço registrado no ledger
type Usuario struct {
	Endereco     string `json:"endereco"`
	ChavePublica string `json:"chave_publica"`
	Nome         string `json:"nome"`
	Empresa      string `json:"empresa"`
	Documento    string `json:"documento"` // Hash do CPF: identifica a pessoa
	Bloco        int    `json:"bloco"`
}

// Bloqueio são os créditos de um itinerário, comprometidos na reserva
type Bloqueio struct {
	ID           string        `json:"id"` // ID da transação de BLOQUEIO
	Passageiro   string        `json:"passageiro"`
	Dados        DadosBloqueio `json:"dados"`
	Total        int64         `json:"total"`
	Situacao     string        `json:"situacao"`
	Bloco        int           `json:"bloco"`
	Encerramento string        `json:"encerramento,omitempty"` // Transação que liberou ou cancelou
}

// TemMotorista indica se o endereço é motorista de algum trecho do bloqueio
func (b *Bloqueio) TemMotorista(endereco string) bool {
	for _, item := range b.Dados.Itens {
		if item.Motorista == endereco {
			return true
		}
	}
	return false
}

// Ocorrencia é um registro de reputação, permanente e ligado à pessoa
type Ocorrencia struct {
	Tipo      string `json:"tipo"`
	Nota      int    `json:"nota,omitempty"`
	Autor     string `json:"autor"` // Endereço de quem originou o registro
	Alvo      string `json:"alvo"`  // Endereço de quem recebeu
	Bloqueio  string `json:"bloqueio,omitempty"`
	Detalhe   string `json:"detalhe,omitempty"`
	Transacao string `json:"transacao"`
	Bloco     int    `json:"bloco"`
	Timestamp int64  `json:"timestamp"`
}

// Pessoa junta todos os endereços de um mesmo CPF e todo o seu histórico
type Pessoa struct {
	Documento   string       `json:"documento"`
	Enderecos   []string     `json:"enderecos"`
	Ocorrencias []Ocorrencia `json:"ocorrencias"`
}

// ResumoReputacao é o que o passageiro vê antes de escolher uma carona
type ResumoReputacao struct {
	Avaliacoes           int     `json:"avaliacoes"`
	Media                float64 `json:"media"`
	Ausencias            int     `json:"ausencias"`
	CancelamentosTardios int     `json:"cancelamentos_tardios"`
	CaronasCanceladas    int     `json:"caronas_canceladas"`
	Denuncias            int     `json:"denuncias"`
	Contas               int     `json:"contas"` // Quantos endereços a mesma pessoa já usou
}

// Estado é o resultado de aplicar todas as transações da cadeia
type Estado struct {
	Saldos            map[string]int64     // Endereço -> créditos livres (centavos)
	Usuarios          map[string]*Usuario  // Endereço -> usuário
	Pessoas           map[string]*Pessoa   // Hash do CPF -> pessoa
	Bloqueios         map[string]*Bloqueio // ID do bloqueio -> bloqueio
	Transacoes        map[string]int       // ID da transação -> índice do bloco (-1 = pendente)
	empresas          map[string]string    // Endereço da empresa -> ID da empresa
	chavesEmpresas    map[string]string    // ID da empresa -> chave pública
	porNome           map[string]string    // "empresa/nome" -> endereço
	caronasCanceladas map[string]bool      // "carona|motorista" já cancelada
	unicos            map[string]bool      // Registros que só podem existir uma vez (avaliação, ausência...)
}

// EstadoInicial é o estado antes do primeiro bloco: só as empresas do gênese
func (g *Genesis) EstadoInicial() *Estado {
	e := &Estado{
		Saldos:            make(map[string]int64),
		Usuarios:          make(map[string]*Usuario),
		Pessoas:           make(map[string]*Pessoa),
		Bloqueios:         make(map[string]*Bloqueio),
		Transacoes:        make(map[string]int),
		empresas:          make(map[string]string),
		chavesEmpresas:    make(map[string]string),
		porNome:           make(map[string]string),
		caronasCanceladas: make(map[string]bool),
		unicos:            make(map[string]bool),
	}
	for _, a := range g.Autoridades {
		e.empresas[Endereco(a.ChavePublica)] = a.ID
		e.chavesEmpresas[a.ID] = a.ChavePublica
	}
	return e
}

// Cópia independente do estado, pra testar transações sem mexer no original
func (e *Estado) Clone() *Estado {
	c := &Estado{
		Saldos:            make(map[string]int64, len(e.Saldos)),
		Usuarios:          make(map[string]*Usuario, len(e.Usuarios)),
		Pessoas:           make(map[string]*Pessoa, len(e.Pessoas)),
		Bloqueios:         make(map[string]*Bloqueio, len(e.Bloqueios)),
		Transacoes:        make(map[string]int, len(e.Transacoes)),
		empresas:          e.empresas,       // Fixo depois do gênese
		chavesEmpresas:    e.chavesEmpresas, // Fixo depois do gênese
		porNome:           make(map[string]string, len(e.porNome)),
		caronasCanceladas: make(map[string]bool, len(e.caronasCanceladas)),
		unicos:            make(map[string]bool, len(e.unicos)),
	}
	for k, v := range e.Saldos {
		c.Saldos[k] = v
	}
	for k, v := range e.Usuarios {
		c.Usuarios[k] = v // Usuário não muda depois de registrado
	}
	for k, v := range e.Pessoas {
		p := *v
		p.Enderecos = append([]string(nil), v.Enderecos...)
		p.Ocorrencias = append([]Ocorrencia(nil), v.Ocorrencias...)
		c.Pessoas[k] = &p
	}
	for k, v := range e.Bloqueios {
		b := *v
		c.Bloqueios[k] = &b
	}
	for k, v := range e.Transacoes {
		c.Transacoes[k] = v
	}
	for k, v := range e.porNome {
		c.porNome[k] = v
	}
	for k, v := range e.caronasCanceladas {
		c.caronasCanceladas[k] = v
	}
	for k, v := range e.unicos {
		c.unicos[k] = v
	}
	return c
}

// ---------- Consultas ----------

// EnderecoDe devolve o endereço registrado com o nome, na empresa dada
func (e *Estado) EnderecoDe(empresa, nome string) (string, bool) {
	end, ok := e.porNome[empresa+"/"+nome]
	return end, ok
}

// EmpresaDoEndereco devolve o ID da empresa, se o endereço for de uma empresa
func (e *Estado) EmpresaDoEndereco(endereco string) (string, bool) {
	id, ok := e.empresas[endereco]
	return id, ok
}

// Bloqueado soma os créditos do endereço comprometidos em bloqueios abertos
func (e *Estado) Bloqueado(endereco string) int64 {
	var total int64
	for _, b := range e.Bloqueios {
		if b.Passageiro == endereco && b.Situacao == Aberto {
			total += b.Total
		}
	}
	return total
}

// Reputacao devolve a pessoa dona do endereço e o resumo do seu histórico
func (e *Estado) Reputacao(endereco string) (*Pessoa, ResumoReputacao, bool) {
	u, ok := e.Usuarios[endereco]
	if !ok {
		return nil, ResumoReputacao{}, false
	}
	p := e.Pessoas[u.Documento]
	return p, Resume(p), true
}

// Resume conta as ocorrências da pessoa
func Resume(p *Pessoa) ResumoReputacao {
	var r ResumoReputacao
	if p == nil {
		return r
	}
	r.Contas = len(p.Enderecos)
	soma := 0
	for _, o := range p.Ocorrencias {
		switch o.Tipo {
		case OcorrenciaAvaliacao:
			r.Avaliacoes++
			soma += o.Nota
		case OcorrenciaAusencia:
			r.Ausencias++
		case OcorrenciaCancelamentoTardio:
			r.CancelamentosTardios++
		case OcorrenciaCaronaCancelada:
			r.CaronasCanceladas++
		case OcorrenciaDenuncia:
			r.Denuncias++
		}
	}
	if r.Avaliacoes > 0 {
		r.Media = float64(soma) / float64(r.Avaliacoes)
	}
	return r
}

// NomeDe devolve "nome@empresa" para exibição (ou o próprio endereço abreviado)
func (e *Estado) NomeDe(endereco string) string {
	if u, ok := e.Usuarios[endereco]; ok {
		return u.Nome + "@" + u.Empresa
	}
	if id, ok := e.empresas[endereco]; ok {
		return "empresa " + id
	}
	return Abrevia(endereco)
}

// BloqueiosDe lista os bloqueios em que o endereço é passageiro ou motorista
func (e *Estado) BloqueiosDe(endereco string) []*Bloqueio {
	var lista []*Bloqueio
	for _, b := range e.Bloqueios {
		if b.Passageiro == endereco || b.TemMotorista(endereco) {
			lista = append(lista, b)
		}
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].Bloco < lista[j].Bloco })
	return lista
}

// ---------- Aplicação das transações ----------

// Confere a transação e, se for válida, aplica o efeito. ts é o horário do bloco
func (e *Estado) Aplica(t Transacao, ts int64, bloco int) error {
	if _, repetida := e.Transacoes[t.ID]; repetida {
		return errors.New("transacao repetida")
	}
	if err := t.Verifica(); err != nil {
		return err
	}
	var err error
	switch t.Tipo {
	case TipoRegistro:
		err = e.aplicaRegistro(t, bloco)
	case TipoDeposito:
		err = e.aplicaDeposito(t)
	case TipoBloqueio:
		err = e.aplicaBloqueio(t, ts, bloco)
	case TipoLiberacao:
		err = e.aplicaLiberacao(t, ts)
	case TipoCancelamento:
		err = e.aplicaCancelamento(t, ts, bloco)
	case TipoCancelamentoCarona:
		err = e.aplicaCancelamentoCarona(t, ts, bloco)
	case TipoAvaliacao:
		err = e.aplicaAvaliacao(t, ts, bloco)
	case TipoAusencia:
		err = e.aplicaAusencia(t, ts, bloco)
	case TipoDenuncia:
		err = e.aplicaDenuncia(t, ts, bloco)
	default:
		err = fmt.Errorf("tipo de transacao desconhecido: %s", t.Tipo)
	}
	if err != nil {
		return err
	}
	e.Transacoes[t.ID] = bloco
	return nil
}

// usuario exige que o autor da transação esteja registrado
func (e *Estado) usuario(t Transacao) (*Usuario, error) {
	u, ok := e.Usuarios[t.Autor()]
	if !ok {
		return nil, errors.New("autor nao registrado no ledger")
	}
	return u, nil
}

// REGISTRO: o usuário assina e a empresa coassina
func (e *Estado) aplicaRegistro(t Transacao, bloco int) error {
	var d DadosRegistro
	if err := t.LeDados(&d); err != nil {
		return err
	}
	if d.Nome == "" || len(d.Nome) > 40 || strings.ContainsAny(d.Nome, "/@") {
		return errors.New("nome invalido")
	}
	chaveEmpresa, ok := e.chavesEmpresas[d.Empresa]
	if !ok {
		return fmt.Errorf("empresa %q nao pertence ao consorcio", d.Empresa)
	}
	if !VerificaHash(chaveEmpresa, t.ID, t.Coassinatura) {
		return errors.New("registro sem a assinatura da empresa")
	}
	autor := t.Autor()
	if _, existe := e.Usuarios[autor]; existe {
		return errors.New("endereco ja registrado")
	}
	if _, existe := e.porNome[d.Empresa+"/"+d.Nome]; existe {
		return errors.New("nome ja registrado nesta empresa")
	}
	if len(d.Documento) != 64 {
		return errors.New("documento invalido")
	}

	e.Usuarios[autor] = &Usuario{
		Endereco:     autor,
		ChavePublica: t.ChavePublica,
		Nome:         d.Nome,
		Empresa:      d.Empresa,
		Documento:    d.Documento,
		Bloco:        bloco,
	}
	e.porNome[d.Empresa+"/"+d.Nome] = autor
	p, existe := e.Pessoas[d.Documento]
	if !existe {
		p = &Pessoa{Documento: d.Documento}
		e.Pessoas[d.Documento] = p
	}
	// A mesma pessoa noutra conta: o histórico anterior continua ligado a ela
	p.Enderecos = append(p.Enderecos, autor)
	return nil
}

// DEPOSITO: só uma empresa do consórcio emite créditos, e só para um usuário seu
func (e *Estado) aplicaDeposito(t Transacao) error {
	empresa, ok := e.empresas[t.Autor()]
	if !ok {
		return errors.New("so as empresas do consorcio emitem creditos")
	}
	var d DadosDeposito
	if err := t.LeDados(&d); err != nil {
		return err
	}
	if d.Valor <= 0 || d.Valor > maxDeposito {
		return errors.New("valor de deposito invalido")
	}
	u, ok := e.Usuarios[d.Destino]
	if !ok {
		return errors.New("destino nao registrado")
	}
	if u.Empresa != empresa {
		return errors.New("a empresa so emite creditos para os seus proprios usuarios")
	}
	e.Saldos[d.Destino] += d.Valor
	return nil
}

// BLOQUEIO: compromete os créditos do itinerário. Sem saldo é recusado (evita gasto duplo)
func (e *Estado) aplicaBloqueio(t Transacao, ts int64, bloco int) error {
	passageiro, err := e.usuario(t)
	if err != nil {
		return err
	}
	var d DadosBloqueio
	if err := t.LeDados(&d); err != nil {
		return err
	}
	if bloco > d.ValidoAte {
		return fmt.Errorf("bloqueio fora da validade (valia ate o bloco %d)", d.ValidoAte)
	}
	if d.ValidoAte > bloco+maxJanela {
		return errors.New("validade do bloqueio longa demais")
	}
	if _, err := LeData(d.Data); err != nil {
		return err
	}
	if len(d.Itens) == 0 || len(d.Itens) > maxItens {
		return errors.New("quantidade de itens invalida")
	}
	var total int64
	for _, item := range d.Itens {
		if item.Valor <= 0 || item.CaronaID == "" {
			return errors.New("item de bloqueio invalido")
		}
		if _, ok := e.Usuarios[item.Motorista]; !ok {
			return fmt.Errorf("motorista da carona %s nao registrado", item.CaronaID)
		}
		if item.Motorista == passageiro.Endereco {
			return errors.New("o passageiro nao pode reservar a propria carona")
		}
		if e.caronasCanceladas[item.CaronaID+"|"+item.Motorista] {
			return fmt.Errorf("carona %s ja foi cancelada", item.CaronaID)
		}
		total += item.Valor
	}
	if e.Saldos[passageiro.Endereco] < total {
		return fmt.Errorf("saldo insuficiente: necessario %s, disponivel %s",
			FormataCreditos(total), FormataCreditos(e.Saldos[passageiro.Endereco]))
	}

	e.Saldos[passageiro.Endereco] -= total
	e.Bloqueios[t.ID] = &Bloqueio{
		ID:         t.ID,
		Passageiro: passageiro.Endereco,
		Dados:      d,
		Total:      total,
		Situacao:   Aberto,
		Bloco:      bloco,
	}
	return nil
}

// Busca o bloqueio apontado pela transação
func (e *Estado) bloqueioReferenciado(t Transacao) (*Bloqueio, error) {
	var d DadosReferencia
	if err := t.LeDados(&d); err != nil {
		return nil, err
	}
	b, ok := e.Bloqueios[d.Bloqueio]
	if !ok {
		return nil, errors.New("bloqueio nao encontrado")
	}
	return b, nil
}

// LIBERACAO: paga todos os motoristas de uma vez. O motorista só libera depois
// do dia da viagem
func (e *Estado) aplicaLiberacao(t Transacao, ts int64) error {
	b, err := e.bloqueioReferenciado(t)
	if err != nil {
		return err
	}
	if b.Situacao != Aberto {
		return fmt.Errorf("bloqueio ja %s", b.Situacao)
	}
	autor := t.Autor()
	if autor != b.Passageiro {
		if !b.TemMotorista(autor) {
			return errors.New("so o passageiro ou um motorista do itinerario libera o pagamento")
		}
		viagem, _ := LeData(b.Dados.Data)
		if !DiaDe(ts).After(viagem) {
			return errors.New("o motorista so pode liberar o pagamento depois do dia da viagem")
		}
	}

	for _, item := range b.Dados.Itens {
		e.Saldos[item.Motorista] += item.Valor
	}
	b.Situacao = Liberado
	b.Encerramento = t.ID
	return nil
}

// CANCELAMENTO: antes do dia devolve tudo, no dia devolve 50%, depois não pode
func (e *Estado) aplicaCancelamento(t Transacao, ts int64, bloco int) error {
	b, err := e.bloqueioReferenciado(t)
	if err != nil {
		return err
	}
	if t.Autor() != b.Passageiro {
		return errors.New("so o passageiro cancela a propria reserva")
	}
	if b.Situacao != Aberto {
		return fmt.Errorf("bloqueio ja %s", b.Situacao)
	}
	viagem, _ := LeData(b.Dados.Data)
	dia := DiaDe(ts)
	if dia.After(viagem) {
		return errors.New("a viagem ja aconteceu: o cancelamento nao e mais permitido")
	}

	if dia.Before(viagem) {
		e.Saldos[b.Passageiro] += b.Total
	} else {
		var devolvido int64
		for _, item := range b.Dados.Itens {
			retido := item.Valor / 2
			e.Saldos[item.Motorista] += retido
			devolvido += item.Valor - retido
		}
		e.Saldos[b.Passageiro] += devolvido
		e.registraOcorrencia(Ocorrencia{
			Tipo: OcorrenciaCancelamentoTardio, Autor: b.Passageiro, Alvo: b.Passageiro,
			Bloqueio: b.ID, Detalhe: "cancelou no dia da viagem (50% retido)",
			Transacao: t.ID, Bloco: bloco, Timestamp: ts,
		})
	}
	b.Situacao = Cancelado
	b.Encerramento = t.ID
	return nil
}

// CANCELAMENTO_CARONA: devolve tudo aos itinerários que usavam a carona
func (e *Estado) aplicaCancelamentoCarona(t Transacao, ts int64, bloco int) error {
	motorista, err := e.usuario(t)
	if err != nil {
		return err
	}
	var d DadosCancelamentoCarona
	if err := t.LeDados(&d); err != nil {
		return err
	}
	viagem, err := LeData(d.Data)
	if err != nil {
		return err
	}
	chave := d.CaronaID + "|" + motorista.Endereco
	if d.CaronaID == "" || e.caronasCanceladas[chave] {
		return errors.New("carona invalida ou ja cancelada")
	}
	var afetados []*Bloqueio
	for _, b := range e.Bloqueios {
		if b.Situacao != Aberto {
			continue
		}
		for _, item := range b.Dados.Itens {
			if item.CaronaID == d.CaronaID && item.Motorista == motorista.Endereco {
				afetados = append(afetados, b)
				break
			}
		}
	}

	e.caronasCanceladas[chave] = true
	for _, b := range afetados {
		e.Saldos[b.Passageiro] += b.Total
		b.Situacao = Cancelado
		b.Encerramento = t.ID
	}
	detalhe := fmt.Sprintf("carona %s cancelada (%d reserva(s) afetada(s))", d.CaronaID, len(afetados))
	tipo := OcorrenciaCaronaCancelada
	if len(afetados) > 0 && !DiaDe(ts).Before(viagem) {
		tipo = OcorrenciaCancelamentoTardio
	}
	e.registraOcorrencia(Ocorrencia{
		Tipo: tipo, Autor: motorista.Endereco, Alvo: motorista.Endereco,
		Detalhe: detalhe, Transacao: t.ID, Bloco: bloco, Timestamp: ts,
	})
	return nil
}

// Autor e alvo em lados opostos da mesma viagem (passageiro e motorista)
func ladoOposto(b *Bloqueio, autor, alvo string) bool {
	if autor == b.Passageiro {
		return b.TemMotorista(alvo)
	}
	return b.TemMotorista(autor) && alvo == b.Passageiro
}

// AVALIACAO: só depois da viagem concluída, e uma vez por avaliado
func (e *Estado) aplicaAvaliacao(t Transacao, ts int64, bloco int) error {
	var d DadosAvaliacao
	if err := t.LeDados(&d); err != nil {
		return err
	}
	b, ok := e.Bloqueios[d.Bloqueio]
	if !ok {
		return errors.New("bloqueio nao encontrado")
	}
	autor := t.Autor()
	if !ladoOposto(b, autor, d.Avaliado) {
		return errors.New("so quem participou da viagem avalia, e so o outro lado dela")
	}
	if b.Situacao != Liberado {
		return errors.New("a viagem ainda nao foi concluida")
	}
	if d.Nota < 1 || d.Nota > 5 || len(d.Comentario) > maxTexto {
		return errors.New("nota deve ser de 1 a 5 (comentario com ate 200 caracteres)")
	}
	unico := "avaliacao|" + b.ID + "|" + autor + "|" + d.Avaliado
	if e.unicos[unico] {
		return errors.New("esta viagem ja foi avaliada por este autor")
	}

	e.unicos[unico] = true
	e.registraOcorrencia(Ocorrencia{
		Tipo: OcorrenciaAvaliacao, Nota: d.Nota, Autor: autor, Alvo: d.Avaliado,
		Bloqueio: b.ID, Detalhe: d.Comentario, Transacao: t.ID, Bloco: bloco, Timestamp: ts,
	})
	return nil
}

// AUSENCIA: o motorista registra que o passageiro não embarcou
func (e *Estado) aplicaAusencia(t Transacao, ts int64, bloco int) error {
	b, err := e.bloqueioReferenciado(t)
	if err != nil {
		return err
	}
	autor := t.Autor()
	if !b.TemMotorista(autor) {
		return errors.New("so um motorista do itinerario registra ausencia")
	}
	if b.Situacao == Cancelado {
		return errors.New("a reserva foi cancelada")
	}
	viagem, _ := LeData(b.Dados.Data)
	if DiaDe(ts).Before(viagem) {
		return errors.New("a ausencia so pode ser registrada a partir do dia da viagem")
	}
	unico := "ausencia|" + b.ID + "|" + autor
	if e.unicos[unico] {
		return errors.New("ausencia ja registrada por este motorista")
	}

	e.unicos[unico] = true
	e.registraOcorrencia(Ocorrencia{
		Tipo: OcorrenciaAusencia, Autor: autor, Alvo: b.Passageiro, Bloqueio: b.ID,
		Detalhe: "passageiro nao embarcou", Transacao: t.ID, Bloco: bloco, Timestamp: ts,
	})
	return nil
}

// DENUNCIA: entre participantes de uma mesma reserva, uma por autor e denunciado
func (e *Estado) aplicaDenuncia(t Transacao, ts int64, bloco int) error {
	var d DadosDenuncia
	if err := t.LeDados(&d); err != nil {
		return err
	}
	b, ok := e.Bloqueios[d.Bloqueio]
	if !ok {
		return errors.New("bloqueio nao encontrado")
	}
	autor := t.Autor()
	if !ladoOposto(b, autor, d.Denunciado) {
		return errors.New("so participantes da mesma reserva podem se denunciar")
	}
	if strings.TrimSpace(d.Motivo) == "" || len(d.Motivo) > maxTexto {
		return errors.New("motivo obrigatorio (ate 200 caracteres)")
	}
	unico := "denuncia|" + b.ID + "|" + autor + "|" + d.Denunciado
	if e.unicos[unico] {
		return errors.New("denuncia ja registrada")
	}

	e.unicos[unico] = true
	e.registraOcorrencia(Ocorrencia{
		Tipo: OcorrenciaDenuncia, Autor: autor, Alvo: d.Denunciado, Bloqueio: b.ID,
		Detalhe: d.Motivo, Transacao: t.ID, Bloco: bloco, Timestamp: ts,
	})
	return nil
}

// registraOcorrencia guarda a ocorrência na pessoa dona do endereço alvo
func (e *Estado) registraOcorrencia(o Ocorrencia) {
	u, ok := e.Usuarios[o.Alvo]
	if !ok {
		return
	}
	if p, ok := e.Pessoas[u.Documento]; ok {
		p.Ocorrencias = append(p.Ocorrencias, o)
	}
}

// ---------- Funções auxiliares ----------

// LeData converte "DD/MM/AAAA" numa data
func LeData(data string) (time.Time, error) {
	t, err := time.ParseInLocation("02/01/2006", data, fusoConsorcio)
	if err != nil {
		return time.Time{}, fmt.Errorf("data invalida: %q", data)
	}
	return t, nil
}

// DiaDe devolve o dia (à meia-noite, no fuso do consórcio) de um timestamp em ms
func DiaDe(ts int64) time.Time {
	t := time.UnixMilli(ts).In(fusoConsorcio)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, fusoConsorcio)
}

// FormataCreditos mostra centavos como "12,50"
func FormataCreditos(centavos int64) string {
	sinal := ""
	if centavos < 0 {
		sinal = "-"
		centavos = -centavos
	}
	return fmt.Sprintf("%s%d,%02d", sinal, centavos/100, centavos%100)
}

// Centavos converte um preço em reais (float) para centavos
func Centavos(valor float64) int64 {
	if valor < 0 {
		return -int64(-valor*100 + 0.5)
	}
	return int64(valor*100 + 0.5)
}

// Abrevia mostra só o início de um hash ou endereço
func Abrevia(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

// FormataHorario mostra um timestamp em ms no fuso do consórcio
func FormataHorario(ts int64) string {
	return time.UnixMilli(ts).In(fusoConsorcio).Format("02/01/2006 15:04:05")
}
