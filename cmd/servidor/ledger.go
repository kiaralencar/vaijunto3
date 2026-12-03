// Nó da blockchain da empresa, rodando no mesmo processo do servidor.
// Guarda a cadeia completa, junta as transações pendentes, assina blocos na vez
// da empresa e troca transações e blocos com os vizinhos. De tempos em tempos
// revalida os blocos gravados em disco: se achar adulteração, descarta os blocos
// inválidos e busca a cadeia correta nos vizinhos.
// Nenhuma chamada de rede é feita com o mutex do nó travado.
package main

import (
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"vaijunto/internal/blockchain"
)

// Intervalos das rotinas do nó
const (
	intervaloProducao       = 100 * time.Millisecond // Frequência com que o nó confere se pode produzir
	intervaloSincronizacao  = 3 * time.Second        // Comparação com a cadeia dos vizinhos
	intervaloEsperaInclusao = 100 * time.Millisecond // Espera entre consultas ao aguardar uma transação
	margemBlocos            = 2                      // Blocos além da validade pra dar o bloqueio como perdido
)

// Erros devolvidos ao aguardar a inclusão de uma transação
var (
	errTempoEsgotado   = errors.New("a transacao nao entrou em nenhum bloco a tempo (rede sem maioria de empresas ativas?)")
	errValidadeVencida = errors.New("a cadeia passou da validade do bloqueio sem registra-lo")
	errSemMaisPeso     = errors.New("cadeia valida, mas sem mais peso que a local: a local foi mantida")
)

// No guarda a cadeia desta empresa e o estado calculado a partir dela
type No struct {
	mu          sync.Mutex
	s           *Servidor
	g           *blockchain.Genesis
	chave       *ecdsa.PrivateKey
	empresa     string
	arm         *Armazenamento
	intervalo   time.Duration
	blocos      []blockchain.Bloco
	estado      *blockchain.Estado // Estado ao fim da cadeia
	peso        int64
	pendentes   []blockchain.Transacao
	pendente    *blockchain.Estado // Estado da cadeia + transações pendentes
	desde       time.Time          // Desde quando há transações esperando bloco
	descartadas map[string]string  // Transações que deixaram de ser válidas -> motivo
	rejeitadas  map[string]bool    // Cadeias já rejeitadas (para não repetir o aviso)
	acorda      chan struct{}
}

// Resumo da cadeia, trocado entre os nós para decidir quem está atrás
type ResumoCadeia struct {
	Empresa string `json:"empresa"`
	Altura  int    `json:"altura"` // Índice do último bloco
	Peso    int64  `json:"peso"`
	Topo    string `json:"topo"` // Hash do último bloco
}

// Cria o nó e carrega a cadeia gravada em disco, descartando o que não for válido
func NovoNo(s *Servidor, g *blockchain.Genesis, chave *ecdsa.PrivateKey, arm *Armazenamento, intervalo time.Duration) *No {
	n := &No{
		s:           s,
		g:           g,
		chave:       chave,
		empresa:     s.cfg.Empresa,
		arm:         arm,
		intervalo:   intervalo,
		blocos:      []blockchain.Bloco{g.Bloco()},
		estado:      g.EstadoInicial(),
		descartadas: make(map[string]string),
		rejeitadas:  make(map[string]bool),
		acorda:      make(chan struct{}, 1),
	}
	n.mu.Lock()
	n.verificaHistoricoLocal()
	n.recalculaPendentes()
	n.mu.Unlock()
	fmt.Printf("[cadeia] %d bloco(s) carregado(s) do disco, peso %d\n", len(n.blocos)-1, n.peso)
	return n
}

// Dispara as rotinas de fundo do nó
func (n *No) Inicia(verificacao time.Duration) {
	go n.rotinaProducao()
	go n.rotinaSincronizacao(verificacao)
}

// ---------- Consultas ----------

// Executa f com o estado da cadeia travado (f não deve guardar ponteiros do estado)
func (n *No) Consulta(f func(e *blockchain.Estado)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	f(n.estado)
}

// Resumo devolve altura, peso e topo da cadeia
func (n *No) Resumo() ResumoCadeia {
	n.mu.Lock()
	defer n.mu.Unlock()
	topo := n.blocos[len(n.blocos)-1]
	return ResumoCadeia{Empresa: n.empresa, Altura: topo.Indice, Peso: n.peso, Topo: topo.Hash}
}

// Cadeia devolve uma cópia dos blocos a partir do índice dado
func (n *No) Cadeia(desde int) []blockchain.Bloco {
	n.mu.Lock()
	defer n.mu.Unlock()
	if desde < 0 || desde >= len(n.blocos) {
		desde = 0
	}
	return append([]blockchain.Bloco(nil), n.blocos[desde:]...)
}

// Índice do último bloco da cadeia
func (n *No) Altura() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.blocos) - 1
}

// Incluida devolve o bloco em que a transação entrou, se já entrou
func (n *No) Incluida(id string) (int, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	b, ok := n.estado.Transacoes[id]
	return b, ok
}

// ---------- Transações ----------

// Confere a transação, põe na fila e repassa aos vizinhos. Repetida não tem efeito
func (n *No) Submete(t blockchain.Transacao) error {
	if err := n.recebeTransacao(t); err != nil {
		return err
	}
	for _, endereco := range n.s.vizinhos.Enderecos() {
		go n.s.requisicaoURL(http.MethodPost, endereco+"/ledger/transacoes", t, nil)
	}
	return nil
}

// recebeTransacao põe a transação na fila (sem repassar)
func (n *No) recebeTransacao(t blockchain.Transacao) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if _, ok := n.estado.Transacoes[t.ID]; ok {
		return nil
	}
	if _, ok := n.pendente.Transacoes[t.ID]; ok {
		return nil
	}
	if err := n.pendente.Aplica(t, time.Now().UnixMilli(), len(n.blocos)); err != nil {
		return err
	}
	delete(n.descartadas, t.ID)
	n.pendentes = append(n.pendentes, t)
	if len(n.pendentes) == 1 {
		n.desde = time.Now()
	}
	n.acordaProducao()
	return nil
}

// Simula confere se a transação seria aceita agora, sem colocá-la na fila
func (n *No) Simula(t blockchain.Transacao) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.pendente.Clone().Aplica(t, time.Now().UnixMilli(), len(n.blocos))
}

// Espera a transação entrar num bloco. validoAte < 0 = sem validade;
// limite zero = espera até a cadeia decidir
func (n *No) AguardaInclusao(id string, validoAte int, limite time.Time) (int, error) {
	for {
		n.mu.Lock()
		bloco, incluida := n.estado.Transacoes[id]
		motivo, descartada := n.descartadas[id]
		altura := len(n.blocos) - 1
		n.mu.Unlock()
		switch {
		case incluida:
			return bloco, nil
		case descartada:
			return 0, fmt.Errorf("transacao recusada pela rede: %s", motivo)
		case validoAte >= 0 && altura >= validoAte+margemBlocos:
			return 0, errValidadeVencida
		case !limite.IsZero() && time.Now().After(limite):
			return 0, errTempoEsgotado
		}
		time.Sleep(intervaloEsperaInclusao)
	}
}

// Submete e espera o bloco (usado nas operações dos clientes)
func (n *No) SubmeteEAguarda(t blockchain.Transacao, espera time.Duration) (int, error) {
	if err := n.Submete(t); err != nil {
		return 0, err
	}
	return n.AguardaInclusao(t.ID, -1, time.Now().Add(espera))
}

// Refaz o estado cadeia + pendentes, tirando o que já entrou ou ficou inválido
func (n *No) recalculaPendentes() {
	n.pendente = n.estado.Clone()
	agora := time.Now().UnixMilli()
	proximo := len(n.blocos)
	var restantes []blockchain.Transacao
	for _, t := range n.pendentes {
		if _, ok := n.estado.Transacoes[t.ID]; ok {
			continue
		}
		if err := n.pendente.Aplica(t, agora, proximo); err != nil {
			n.descartadas[t.ID] = err.Error()
			fmt.Printf("[cadeia] transacao %s (%s) descartada: %v\n", blockchain.Abrevia(t.ID), t.Tipo, err)
			continue
		}
		restantes = append(restantes, t)
	}
	n.pendentes = restantes
	n.desde = time.Now()
}

// ---------- Produção de blocos ----------

func (n *No) acordaProducao() {
	select {
	case n.acorda <- struct{}{}:
	default:
	}
}

// Confere continuamente se esta empresa pode produzir o próximo bloco
func (n *No) rotinaProducao() {
	for {
		select {
		case <-n.acorda:
		case <-time.After(intervaloProducao):
		}
		if b, ok := n.tentaProduzir(); ok {
			fmt.Printf("[bloco] #%d assinado por %s com %d transacao(oes)%s\n",
				b.Indice, n.empresa, len(b.Transacoes), foraDaVez(n.g, b))
			n.difunde(b)
		}
	}
}

// Monta e assina um bloco se houver transações e for a vez da empresa
// (ou se quem é da vez já demorou demais)
func (n *No) tentaProduzir() (blockchain.Bloco, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.pendentes) == 0 {
		return blockchain.Bloco{}, false
	}
	posicao := -1
	for i, id := range n.g.OrdemDeProducao(n.blocos) {
		if id == n.empresa {
			posicao = i
		}
	}
	if posicao < 0 {
		return blockchain.Bloco{}, false // Assinou recentemente: precisa esperar outra empresa
	}
	if time.Since(n.desde) < n.intervalo*time.Duration(1+posicao) {
		return blockchain.Bloco{}, false
	}

	topo := n.blocos[len(n.blocos)-1]
	ts := max(time.Now().UnixMilli(), topo.Timestamp+1)
	estado := n.estado.Clone()
	var incluidas []blockchain.Transacao
	for _, t := range n.pendentes {
		if len(incluidas) == blockchain.MaxTransacoesPorBloco {
			break
		}
		if err := estado.Aplica(t, ts, topo.Indice+1); err != nil {
			n.descartadas[t.ID] = err.Error()
			fmt.Printf("[cadeia] transacao %s (%s) descartada: %v\n", blockchain.Abrevia(t.ID), t.Tipo, err)
			continue
		}
		incluidas = append(incluidas, t)
	}
	if len(incluidas) == 0 {
		n.recalculaPendentes()
		return blockchain.Bloco{}, false
	}
	b, err := blockchain.NovoBloco(topo, incluidas, n.empresa, n.chave, ts)
	if err != nil {
		fmt.Println("[cadeia] erro ao assinar bloco:", err)
		return blockchain.Bloco{}, false
	}
	n.anexa(b, estado)
	return b, true
}

// anexa acrescenta um bloco já validado ao topo, grava em disco e atualiza a fila
func (n *No) anexa(b blockchain.Bloco, estado *blockchain.Estado) {
	n.blocos = append(n.blocos, b)
	n.estado = estado
	n.peso += n.g.Peso(b)
	n.arm.Grava(tipoBloco, nomeArquivoBloco(b.Indice), b)
	n.recalculaPendentes()
}

// Envia o bloco a todos os vizinhos
func (n *No) difunde(b blockchain.Bloco) {
	for _, endereco := range n.s.vizinhos.Enderecos() {
		go n.s.requisicaoURL(http.MethodPost, endereco+"/ledger/blocos", b, nil)
	}
}

// ---------- Recebimento e sincronização ----------

// RecebeBloco trata um bloco enviado por um vizinho
func (n *No) RecebeBloco(b blockchain.Bloco, origem string) error {
	if err := b.VerificaIntegridade(); err != nil {
		fmt.Printf("[cadeia] bloco #%d de %s REJEITADO: %v\n", b.Indice, origem, err)
		return err
	}
	n.mu.Lock()
	if b.Indice >= 0 && b.Indice < len(n.blocos) && n.blocos[b.Indice].Hash == b.Hash {
		n.mu.Unlock()
		return nil // Já conhecido
	}
	topo := n.blocos[len(n.blocos)-1]
	if b.Indice == topo.Indice+1 && b.HashAnterior == topo.Hash {
		estado := n.estado.Clone()
		if err := n.g.ValidaBloco(n.blocos, b, estado, time.Now().UnixMilli()); err != nil {
			n.mu.Unlock()
			fmt.Printf("[cadeia] bloco #%d de %s REJEITADO: %v\n", b.Indice, origem, err)
			return err
		}
		n.anexa(b, estado)
		n.mu.Unlock()
		fmt.Printf("[bloco] #%d recebido de %s (assinado por %s, %d transacao(oes))\n", b.Indice, origem, b.Validador, len(b.Transacoes))
		return nil
	}
	n.mu.Unlock()

	// Não se encaixa no topo: compara com a cadeia inteira de quem enviou
	endereco, ok := n.s.vizinhos.Endereco(n.s, origem)
	if !ok {
		return fmt.Errorf("origem %q desconhecida", origem)
	}
	return n.sincronizaCom(endereco)
}

// Baixa a cadeia do vizinho, revalida tudo e adota se for válida e mais pesada
func (n *No) sincronizaCom(endereco string) error {
	var blocos []blockchain.Bloco
	status, err := n.s.requisicaoCom(clienteCadeia, http.MethodGet, endereco+"/ledger/cadeia", nil, &blocos)
	if err != nil || status != http.StatusOK || len(blocos) == 0 {
		return fmt.Errorf("nao foi possivel obter a cadeia de %s", endereco)
	}
	res := n.g.ValidaCadeia(blocos, time.Now().UnixMilli())

	n.mu.Lock()
	defer n.mu.Unlock()
	if res.Erro != nil {
		chave := endereco + "|" + blocos[len(blocos)-1].Hash
		if !n.rejeitadas[chave] {
			n.rejeitadas[chave] = true
			fmt.Printf("[cadeia] cadeia de %s REJEITADA: %v\n", endereco, res.Erro)
		}
		return fmt.Errorf("cadeia rejeitada: %v", res.Erro)
	}
	if res.Peso <= n.peso {
		if res.Validos == len(n.blocos) && blocos[len(blocos)-1].Hash == n.blocos[len(n.blocos)-1].Hash {
			return nil // Mesma cadeia
		}
		return errSemMaisPeso // Em empate, cada nó fica com a sua
	}
	n.troca(blocos, res)
	fmt.Printf("[cadeia] cadeia de %s adotada: %d bloco(s), peso %d\n", endereco, len(blocos)-1, res.Peso)
	return nil
}

// Troca a cadeia local por outra já validada. Transações dos blocos descartados voltam pra fila
func (n *No) troca(novos []blockchain.Bloco, res blockchain.ResultadoValidacao) {
	bifurcacao := 0
	for bifurcacao < len(n.blocos) && bifurcacao < len(novos) && n.blocos[bifurcacao].Hash == novos[bifurcacao].Hash {
		bifurcacao++
	}
	var orfas []blockchain.Transacao
	for _, b := range n.blocos[bifurcacao:] {
		orfas = append(orfas, b.Transacoes...)
	}
	for i := len(novos); i < len(n.blocos); i++ {
		n.arm.Apaga(tipoBloco, nomeArquivoBloco(i))
	}
	for _, b := range novos[bifurcacao:] {
		n.arm.Grava(tipoBloco, nomeArquivoBloco(b.Indice), b)
	}
	n.blocos = novos
	n.estado = res.Estado
	n.peso = res.Peso
	n.pendentes = append(orfas, n.pendentes...)
	n.recalculaPendentes()
	n.acordaProducao()
}

// Compara periodicamente com os vizinhos e revalida o histórico gravado
func (n *No) rotinaSincronizacao(verificacao time.Duration) {
	ultimaVerificacao := time.Now()
	for {
		time.Sleep(intervaloSincronizacao)
		if verificacao > 0 && time.Since(ultimaVerificacao) >= verificacao {
			ultimaVerificacao = time.Now()
			n.mu.Lock()
			adulterado := n.verificaHistoricoLocal()
			n.mu.Unlock()
			if adulterado {
				n.recalculaPendentesComTrava()
			}
		}
		n.sincronizaComTodos()
	}
}

func (n *No) recalculaPendentesComTrava() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.recalculaPendentes()
}

// Busca a cadeia de todo vizinho que tenha mais peso que a local
func (n *No) sincronizaComTodos() {
	meu := n.Resumo()
	for _, endereco := range n.s.vizinhos.Enderecos() {
		var r ResumoCadeia
		status, err := n.s.requisicaoURL(http.MethodGet, endereco+"/ledger/resumo", nil, &r)
		if err != nil || status != http.StatusOK || r.Peso <= meu.Peso {
			continue
		}
		n.sincronizaCom(endereco)
		meu = n.Resumo()
	}
}

// ---------- Histórico local ----------

// Nome do arquivo do bloco com zeros à esquerda, pra ordem alfabética ser a da cadeia
func nomeArquivoBloco(indice int) string {
	return fmt.Sprintf("%08d", indice)
}

// Relê os blocos do disco e descarta tudo a partir do primeiro inválido.
// Devolve true se achou adulteração (chamada com o mutex travado)
func (n *No) verificaHistoricoLocal() bool {
	lidos, problema := n.leBlocosDoDisco()
	cadeia := append([]blockchain.Bloco{n.g.Bloco()}, lidos...)
	res := n.g.ValidaCadeia(cadeia, time.Now().UnixMilli())
	if res.Erro == nil && problema == nil {
		if len(cadeia) > len(n.blocos) || n.blocos[len(n.blocos)-1].Hash != cadeia[len(cadeia)-1].Hash {
			n.blocos, n.estado, n.peso = cadeia, res.Estado, res.Peso
		}
		return false
	}
	motivo := res.Erro
	if motivo == nil {
		motivo = problema
	}
	validos := res.Validos
	fmt.Printf("[verificacao] HISTORICO LOCAL ADULTERADO: %v\n", motivo)
	fmt.Printf("[verificacao] blocos a partir do #%d descartados; a cadeia correta sera obtida dos vizinhos\n", validos)

	// As transações legítimas voltam pela sincronização com os vizinhos
	for i := validos; i < len(cadeia) || i < len(n.blocos); i++ {
		n.arm.Apaga(tipoBloco, nomeArquivoBloco(i))
	}
	n.blocos = cadeia[:validos]
	n.estado = res.Estado
	n.peso = res.Peso
	n.rejeitadas = make(map[string]bool)
	return true
}

// Lê os blocos do disco em ordem, parando no primeiro ilegível ou faltando
func (n *No) leBlocosDoDisco() ([]blockchain.Bloco, error) {
	ids, err := n.arm.Lista(tipoBloco)
	if err != nil {
		return nil, err
	}
	sort.Strings(ids)
	var blocos []blockchain.Bloco
	for i, id := range ids {
		esperado := nomeArquivoBloco(i + 1)
		if id != esperado {
			return blocos, fmt.Errorf("arquivo do bloco %s ausente", esperado)
		}
		dados, err := n.arm.Le(tipoBloco, id)
		if err != nil {
			return blocos, err
		}
		var b blockchain.Bloco
		if err := json.Unmarshal(dados, &b); err != nil {
			return blocos, fmt.Errorf("arquivo do bloco %d ilegivel: %v", i+1, err)
		}
		blocos = append(blocos, b)
	}
	return blocos, nil
}

// ---------- Adulteração (demonstração) ----------

// PedidoAdulteracao descreve o que o nó deve fazer com o próprio histórico
type PedidoAdulteracao struct {
	Modo  string `json:"modo"`  // "valor", "recalcular" ou "apagar"
	Bloco int    `json:"bloco"` // 0 = escolhe automaticamente
}

// RespostaAdulteracao conta o que foi feito e como os vizinhos reagiram
type RespostaAdulteracao struct {
	Descricao string            `json:"descricao"`
	Vizinhos  map[string]string `json:"vizinhos"`
}

// Adultera o próprio histórico (demonstração) e envia o bloco alterado aos vizinhos.
// Modos: valor, recalcular (refaz ID, hashes e assinaturas) e apagar
func (n *No) Adultera(p PedidoAdulteracao) (RespostaAdulteracao, error) {
	n.mu.Lock()
	indice, posTx, err := n.escolheAlvo(p)
	if err != nil {
		n.mu.Unlock()
		return RespostaAdulteracao{}, err
	}
	blocos := make([]blockchain.Bloco, len(n.blocos))
	copy(blocos, n.blocos)
	alvo := &blocos[indice]
	alvo.Transacoes = append([]blockchain.Transacao(nil), alvo.Transacoes...)
	t := &alvo.Transacoes[posTx]
	var descricao string

	switch p.Modo {
	case "valor", "recalcular":
		t.Dados = alteraValor(t.Dados)
		descricao = fmt.Sprintf("bloco #%d: valor da transacao %s (%s) alterado para %s", indice, blockchain.Abrevia(t.ID), t.Tipo, t.Dados)
		if p.Modo == "recalcular" {
			t.ID = t.CalculaID()
			n.reassina(blocos, indice)
			descricao += "; ID, hashes e assinaturas refeitos com a chave de " + n.empresa
		}
	case "apagar":
		descricao = fmt.Sprintf("bloco #%d: transacao %s (%s) apagada; hashes e assinaturas refeitos com a chave de %s",
			indice, blockchain.Abrevia(t.ID), t.Tipo, n.empresa)
		alvo.Transacoes = append(alvo.Transacoes[:posTx], alvo.Transacoes[posTx+1:]...)
		n.reassina(blocos, indice)
	default:
		n.mu.Unlock()
		return RespostaAdulteracao{}, fmt.Errorf("modo desconhecido: %q (use valor, recalcular ou apagar)", p.Modo)
	}

	// Grava o histórico adulterado no lugar do original (memória e disco)
	n.blocos = blocos
	for _, b := range blocos[indice:] {
		n.arm.Grava(tipoBloco, nomeArquivoBloco(b.Indice), b)
	}
	enviado := blocos[indice]
	n.mu.Unlock()
	fmt.Printf("[adulteracao] %s\n", descricao)

	// Envia o bloco adulterado aos vizinhos e registra a resposta de cada um
	resp := RespostaAdulteracao{Descricao: descricao, Vizinhos: make(map[string]string)}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, endereco := range n.s.vizinhos.Enderecos() {
		wg.Add(1)
		go func(endereco string) {
			defer wg.Done()
			var r RespostaErro
			status, err := n.s.requisicaoCom(clienteCadeia, http.MethodPost, endereco+"/ledger/blocos", enviado, &r)
			resultado := "inacessivel"
			switch {
			case err != nil:
			case status == http.StatusOK:
				resultado = "aceitou"
			default:
				resultado = "REJEITOU: " + r.Erro
			}
			mu.Lock()
			resp.Vizinhos[endereco] = resultado
			mu.Unlock()
		}(endereco)
	}
	wg.Wait()
	return resp, nil
}

// Escolhe o bloco e a transação a adulterar (sem bloco, usa o mais recente adequado)
func (n *No) escolheAlvo(p PedidoAdulteracao) (int, int, error) {
	serve := func(t blockchain.Transacao) bool {
		if p.Modo == "apagar" {
			return true
		}
		return strings.Contains(string(t.Dados), `"valor":`) || strings.Contains(string(t.Dados), `"nota":`)
	}
	inicio, fim := len(n.blocos)-1, 1
	if p.Bloco > 0 {
		if p.Bloco >= len(n.blocos) {
			return 0, 0, fmt.Errorf("a cadeia so tem %d bloco(s)", len(n.blocos)-1)
		}
		inicio, fim = p.Bloco, p.Bloco
	}
	for i := inicio; i >= fim; i-- {
		for j, t := range n.blocos[i].Transacoes {
			if serve(t) {
				return i, j, nil
			}
		}
	}
	return 0, 0, errors.New("nenhuma transacao adequada encontrada para adulterar")
}

// Refaz hash e assinatura a partir do bloco desde, com a chave desta empresa
func (n *No) reassina(blocos []blockchain.Bloco, desde int) {
	for i := desde; i < len(blocos); i++ {
		blocos[i].HashAnterior = blocos[i-1].Hash
		blocos[i].Validador = n.empresa
		blocos[i].Sela(n.chave)
	}
}

// Multiplica o valor por 100 (ou inverte a nota) nos dados da transação
func alteraValor(dados json.RawMessage) json.RawMessage {
	var m map[string]interface{}
	if err := json.Unmarshal(dados, &m); err != nil {
		return dados
	}
	if v, ok := m["valor"].(float64); ok {
		m["valor"] = v * 100
	} else if nota, ok := m["nota"].(float64); ok {
		m["nota"] = 6 - nota
	} else if itens, ok := m["itens"].([]interface{}); ok && len(itens) > 0 {
		if item, ok := itens[0].(map[string]interface{}); ok {
			if v, ok := item["valor"].(float64); ok {
				item["valor"] = v * 100
			}
		}
	}
	novo, _ := json.Marshal(m)
	return novo
}

// foraDaVez acrescenta um aviso no log quando o bloco foi assinado fora da vez
func foraDaVez(g *blockchain.Genesis, b blockchain.Bloco) string {
	if g.DaVez(b.Indice) != b.Validador {
		return " (fora da vez; a vez era de " + g.DaVez(b.Indice) + ")"
	}
	return ""
}
