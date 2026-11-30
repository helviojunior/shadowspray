# TODO — ShadowSpray (`shadowspray`)

Orquestrador de **Password Spray** para testes autorizados. Backend 100% Go,
banco único em SQLite, front-end no padrão **ShadowIndex**, canal `/api` com
criptografia de payload adicional (além do TLS).

Este projeto é um **fork do NullOps** (gerenciador de arquivos web em Go): a
infraestrutura de base é reaproveitada, as features de arquivo são descartadas,
a **engine de spray** vem do `o365spray` e a **engenharia de trabalho + UI**
vêm do `shadowindex`.

Legend: `[x]` done · `[ ]` pending · `[~]` partial · `[!]` decisão/risco em aberto

---

## 0. Objetivo e escopo

- Orquestrar password spraying de forma distribuída, resiliente e auditável,
  para engajamentos **autorizados**.
- Banco **único em SQLite** guardando tudo: auth/sessões + controle de spray
  (campanhas, jobs, filas) + resultados (credenciais, tentativas).
- Tela para configurar **hosts Docker** (local via socket ou remoto via tcp/http)
  e distribuir os jobs entre eles (**pool de múltiplos hosts**).
- Reproduzir a engenharia de spray do `o365spray`: separação dos alvos em
  arquivos pequenos (jobs), execução em container Docker, rotação de IP de
  origem (Tor), retentativas, detecção de lockout, dedup e parsing de resultados.
- **Fora de escopo:** todo o gerenciador de arquivos do NullOps (upload/download,
  editor, pads, share links, navegação de diretórios).

### Decisões de arquitetura (confirmadas)

- [x] **Sprayer plugável** — orquestrador agnóstico; imagem/comando do container
      configuráveis. **TrevorSpray é o 1º plugin** (reusa a imagem do o365spray).
- [x] **Pool de múltiplos hosts Docker** — cadastro de N hosts (local + remotos);
      o orquestrador distribui jobs/concorrência entre eles (equivalente aos
      múltiplos agentes do Jenkins; maximiza diversidade de IP de origem).
- [x] **Tor no container por padrão** + proxy externo opcional por pool;
      captura o exit-IP p/ o relatório de utilização.
- [x] **Live updates por long-poll sobre o canal `/api` criptografado** (reusa o
      mecanismo dos *pads* do NullOps; nada de WebSocket puro — atende 100% o
      requisito de payload criptografado).
- [x] **Sem bind-mount (fsmount) nos containers** — os arquivos de spray (entrada)
      e os resultados (saída) trafegam **pela API Docker** (`CopyToContainer` /
      `CopyFromContainer`, stream tar). Vale para host local e remoto por
      igual; o orquestrador nunca depende de FS compartilhado com o host Docker.

---

## 1. Herança — o que vem de cada projeto

### Reaproveitar do NullOps (base atual)  `[x]` = já existe e serve
- [x] CLI em cobra (`cmd/`), layout `main.go`/`cmd`/`internal`/`pkg`, Makefile
      com build local e cross-compile (Windows/Linux/macOS; amd64/386/arm64)
- [x] **Canal `/api` criptografado**: ECDH P-256 → HKDF-SHA256 → AES-256-GCM,
      uma chave por sessão (`pkg/crypto`, `pkg/api`) — **requisito #3**
- [x] **Auth**: scrypt, MFA/TOTP (RFC 6238), throttling por IP, sessões em SQLite
      (SHA-256 do id, chave AES embrulhada, `CryptoKey` não-extraível no browser),
      re-checagem de conta por request (`pkg/auth`, `pkg/session`)
- [x] HTTPS por padrão + ACME/Let's Encrypt; `create-tls`, `add-user`,
      `list-users`/`del-user`/`sessions`/`mfa-qr` (`pkg/tlsutil`, `cmd/`)
- [x] **SQLite puro-Go** (`modernc.org/sqlite`) — **requisito #5**
- [x] **Embed + ofuscação do front servido da RAM** (zip + AES-256-GCM,
      `tools/assetpack`, `pkg/assets`), chave por build (`build/.pepper`)
- [x] Headers de segurança (CSP sem inline), trusted-proxy, audit log, verbosity
- [x] Long-poll sobre canal criptografado (padrão dos *pads*) — **modelo p/ live updates**

### Descartar do NullOps
- [x] Removidos `pkg/fileops`, `pkg/pads`, `pkg/sharelink`, `pkg/uploadreq`,
      `pkg/pathref` e as rotas de arquivo em `pkg/server` (`pads.go`, `share.go`,
      `uploadreq.go`, `pathrefs.go`) + testes do file-manager
- [x] Removidos `senders/` e os flags de arquivo do `cmd/web` (`--root`,
      `--show-hidden`, `--exclude`, `--allow-ext`, `--max-upload`)
- [x] Removido o front-end de arquivos do NullOps (Browser/Editor/Viewer/Pads/
      Transfers/PublicUpload + libs); **mantido** o transporte cifrado
      (`lib/crypto.js`, `lib/api.js`, auth, i18n, componentes `ui/*`)
- [x] README reescrito para ShadowSpray; [ ] INSTALL/docs restantes

### Adotar do o365spray (engine de spray) — a **portar para Go**
- [x] Lógica do `prepara.py`: normalização user→email por domínio, **dedup**
      contra o banco (pular cred já achada <30d, usuário inexistente, combo já
      tentado), split em arquivos randômicos (`--min-lines`/`--max-lines`)
- [x] Runner Docker: build/run da imagem, mount do workdir, UID/GID passthrough,
      `-up <arquivo>`, captura de stdout/arquivos de resultado
- [x] **Tor + proxychains** no container (rotação de IP, captura do exit-IP)
- [x] Retentativas com backoff + **detecção de lockout** ("accounts appear to be
      locked"), contador de `attempt`
- [x] Parsing: `existent_users` / `tried_logins` / `valid_logins` → tabelas
- [x] Relatório de **utilização por IP de origem**
- [x] Schema `spray` / `credentials` / `tried_logins` (Postgres → **SQLite**)
- [x] Dockerfile da imagem trevorspray (reaproveitar `o365spray/Dockerfile` +
      `run.sh` como asset/receita do plugin)

### Adotar do shadowindex (UI + engenharia de trabalho)
- [x] Stack de front: React 19 + CRA/craco + **shadcn/ui** (new-york, neutral) +
      Tailwind + radix + lucide + react-router v7 + axios + **i18n EN/PT-BR** +
      sonner + recharts
- [x] `Layout` com sidebar agrupada, Dashboard, páginas de **Jobs** (cards de
      status + tabs por fila + badges + auto-refresh)
- [x] **Padrão de worker**: singleton DB-polled, tabela de jobs com status
      (pending/running/completed/failed/cancelled), **heartbeat + watchdog** que
      reenfileira órfãos, `max_attempts`, progresso incremental
- [x] Conceito de **ScanPool** (concorrência simultânea, delays min/max,
      include/exclude) → adaptado p/ **Spray Pool**

---

## 2. Rebrand (Fase 0)

- [x] **Armazenamento no local de execução** por padrão (cwd), **não** no HOME;
      flag `--home` muda para `~/.shadowspray`; `--data-dir` sobrepõe ambos
- [x] Módulo Go `github.com/helviojunior/nullops` → `.../shadowspray`
- [x] Binário e comando `nullops` → `shadowspray`; `--data-dir` → `~/.shadowspray`
      (`%USERPROFILE%\.shadowspray` no Windows), DB `shadowspray.db`
- [x] Título/branding "NullOps - Web Resource Manager" → "ShadowSpray"
- [x] ASCII logo (`internal/ascii`), README, INSTALL, LICENSE headers, CI badges
- [x] Ajustar subcomandos: manter `create-tls`, `add-user`/`users`/`sessions`/
      `mfa-qr`, `web`, `version`; remover flags de FS

---

## 3. Modelo de dados — SQLite único (Fase 1)

Portar o schema do o365spray (Postgres) + tabelas de orquestração. Timestamps em
UTC (TEXT ISO-8601 ou INTEGER epoch), PKs `INTEGER PRIMARY KEY AUTOINCREMENT`,
concorrência via transações/`busy_timeout` (WAL ligado).

- [x] **Auth/infra** (herdado): `users`, `sessions`, settings
- [x] `campaigns` — uma campanha de spray (= "build"): nome, domínio, formato de
      linha, min/max linhas, concorrência, pool, janela de execução, criado_por,
      status, timestamps
- [x] `targets` — insumos da campanha: listas de users, passwords, credentials
      (ou referência a arquivos importados)
- [x] `spray_files` / `jobs` — cada arquivo de spray é um **job**: campanha,
      índice, caminho/conteúdo, status, attempt, host atribuído, started_at,
      ended_at, src_ip, is_tor_ip, heartbeat_at, erro
- [x] `credentials` — creds válidas achadas (build, domain, username, password,
      ip, created_at) — índice único + lookup
- [x] `tried_logins` — **tracking de cada tentativa de senha**: username (email
      = domain+username), password, **data/hora** (created_at), **status** e
      **external IP** (ip); índices de dedup/lookup + `ListTriedLogins` com
      busca (username/password/ip/domain) e filtros. Também recebe `user-enum`
- [x] `tenant_info` — **resultado da enumeração do tenant O365** (domínio,
      tenant name/id, namespace type Managed/Federated, auth URL/STS, domínios
      associados, brand/MDI, data da coleta, job de origem) — armazenar todos os
      valores retornados pelo recon
- [x] `docker_hosts` — hosts Docker cadastrados (nome, tipo local/remoto, endpoint
      socket/tcp/http, TLS client certs, status/health, habilitado)
- [x] `spray_pools` — pool: concorrência simultânea, delay min/max, Tor on/off,
      proxy opcional, include/exclude de hosts
- [x] `webhooks` — **engenharia de webhook** p/ alertar sistemas externos ao
      identificar credencial: nome, enabled, **destinatários (1+, chips)**, URL,
      método, **tipo/template de POST** (json, form-urlencoded, custom),
      **corpo com variáveis** (`{username}`, `{password}`, `{domain}`, `{ip}`,
      `{campaign}`, `{instance}`, `{recipient}`), **headers customizados**
      (lista chave/valor, ex.: `Authorization`/`X-Api-Token`, cada um com **flag
      `secret`** → valor **mascarado na UI**), evento gatilho (default:
      credencial encontrada); disparado no `persist()` do orquestrador
- [x] `external_calls` — **trilha de auditoria de requisições HTTP** feitas de
      dentro dos containers (método, URL, IP remoto, status, duração, headers/
      payload mascarados, erro) + **`docker_instance_id`**, `host_id`,
      `campaign_id`, `job_id` e `src_rowid` (fingerprint do container → merge
      idempotente). Espelha o `external_api_calls` do shadowindex.
- [x] `jobs.instance_id` — UUID da instância Docker efêmera que rodou o job
- [x] `job_logs` — **output de console de cada execução Docker** (append em
      streaming); leitura por job e **tail global** (todos os containers em
      execução) estilo console do Jenkins, com `instance_id` por linha
- [x] `audit` / `utilization view` — relatório por IP de origem
- [x] `app_settings` — **Config Geral** (chaves): `spray.max_simultaneous_dockers`
      (processadores/dockers simultâneos), `spray.creds_per_docker` (credenciais
      por docker = linhas por job), `spray.pwd_per_user_limit` +
      `spray.pwd_per_user_window_hours` (**gate anti-lockout**: N senhas distintas
      por usuário por janela, ex. 3/24h) — `SetGate`/`LoadGateFromSettings`
- [x] **Gate anti-lockout** aplicado no `ShouldSkipCombo` (regra 4) e recarregado
      ao salvar settings; testado
- [x] Migrations idempotentes no startup (equivalente ao `ensure_schema`)

---

## 4. Engine de spray em Go (Fase 2)

- [x] **Preparador** (`pkg/prepare`, port do `prepara.py`): normaliza emails por
      domínio, dedup contra o banco (via `SkipFunc`→`ShouldSkipCombo`), gera N
      blocos randômicos (min/max linhas) = jobs; testado
- [x] **Abstração de sprayer plugável** (`pkg/sprayer`): interface `Sprayer`
      (`Plan`/`Parse`), registry de plugins; parse de
      `valid_logins`/`tried_logins`/`existent_users` + lockout + `tor_info.json`
  - [x] Plugin **TrevorSpray** (default) com modos spray/user-enum/tenant-recon
- [x] **Runner Docker** (`pkg/dockerx`) via SDK oficial, local/remoto-TLS,
      execução sem bind-mount (tar in/out), logs demux, remove
- [x] **Assets do container** (`docker/trevorspray/`): Dockerfile, run.sh,
      shim de auditoria Python, IP via Python, Tor condicional (`USE_TOR`)
  - [x] **Modos de operação** do plugin (selecionáveis na campanha/job):
    - [x] `spray` — password spray (fluxo atual)
    - [x] `user-enum` — **enumeração de usuários válidos**; permitir escolher o
          **método do TrevorSpray** (ex.: `--recon`/módulos de enum disponíveis)
    - [x] `tenant-recon` — **enumeração do tenant Office365** (recon do TrevorSpray)
  - [x] **Seleção de método** por job (quais módulos/engines do TrevorSpray usar)
- [x] **Perfis de container** (selecionáveis por job/pool):
  - [x] `full` — com **Tor/proxychains** (rotação de IP) — padrão p/ `spray`
  - [x] `python-direto` — imagem Python **sem Tor** (saída pelo IP do host),
        mais leve e sem o bootstrap de ~120s — opção p/ `user-enum` e padrão p/
        `tenant-recon`
  - [x] `user-enum` pode rodar em **qualquer um dos dois perfis** (direto ou Tor),
        à escolha do operador
- [x] **Docker runner via SDK oficial** (`github.com/docker/docker/client`):
      criar/rodar container, UID/GID, env, remover container — suportando
      endpoint **local (unix socket)** e **remoto (tcp/http, com TLS)**
  - [x] **Sem bind-mount**: injetar os arquivos de spray no container com
        `CopyToContainer` (tar) antes do start; recuperar os resultados com
        `CopyFromContainer` (tar) após o término. Coletar o log via
        `ContainerLogs`. Nada escrito no FS do host Docker.
- [x] **Tor/proxychains** dentro do container (receita do `run.sh`); capturar
      exit-IP (`tor_info.json`); proxy externo opcional por pool
- [x] **Coleta do IP externo via script Python** (não mais `curl`): o boot do
      container busca o IP público por um script Python que usa o mesmo shim de
      auditoria, para que essa requisição também entre na trilha
- [x] **Parser de resultados** → gravar `credentials` / `tried_logins`; detectar
      `valid_logins` e disparar notificação
- [x] **Detecção de lockout** ("Do you want to continue this spray"/locked) →
      marcar job p/ retry
- [x] **Relatório de utilização** por IP de origem (equivalente ao
      `spray_ctrl.py utilization`)

### 4.1 Trilha de auditoria de requisições (shim Python no container)

Como o TrevorSpray é Python, interceptamos **todo o HTTP de saída** dentro do
container e gravamos a trilha — mesmo conceito do `external_http.py`/ExternalCalls
do shadowindex, porém capturado na origem (container) e sincronizado para a base
local sem bind-mount.

- [x] **Shim de `requests`** (e `httpx`/`urllib3` se o TrevorSpray usar):
      fork/monkey-patch instalado no container que registra request+response de
      cada chamada (método, URL, IP remoto, status, duração, headers/payload
      **mascarando segredos**, erro)
- [x] **SQLite por instância no próprio host Docker**: o shim grava num
      `audit.db` local ao container (ex.: `/u01/audit.db`) — nada de rede extra
- [x] **`docker_instance_id`**: UUID gerado na primeira execução e **persistido
      na instância** (arquivo no container) até sua finalização; carimbado em
      **toda** linha da trilha. Gerado pelo orquestrador (Go), injetado por env
      (`SHADOWSPRAY_INSTANCE_ID`) e também persistido pelo container, para
      correlacionar job ↔ instância sem precisar ler de volta
- [x] **IP externo via Python** (ver 4): a coleta do IP público no boot usa o
      shim → vira a 1ª entrada auditada da instância
- [x] **Sync sem bind-mount**: ao finalizar o job, o orquestrador faz
      `CopyFromContainer` do `audit.db`, lê e **faz merge idempotente** em
      `external_calls` (dedup por `instance_id + src_rowid`) com `campaign_id`/
      `job_id`/`host_id`
- [x] **UI**: tela de **Auditoria** lista as chamadas com o `docker_instance_id`
      exibido e **filtrável** (separar por instância), além de provider/status/
      período (espelha ExternalCalls do shadowindex)
- [x] Modelo de dados pronto (`pkg/spraydb`: `external_calls`, `jobs.instance_id`,
      `InsertExternalCall` idempotente, `ListExternalCalls`, `DistinctInstances`)

---

## 5. Orquestrador nativo (Fase 3) — substitui o Jenkinsfile

- [x] **Worker pool** DB-polled (`pkg/orchestrator`): puxa jobs `pending` e
      distribui `pool.Simultaneous` slots por host habilitado (filtro de pool)
- [x] **Retentativas**: `attempt++` e reenfileira (ordena por `attempt ASC`),
      `max_tries` por campanha (default 5); lockout e erro de run/parse retentam
- [x] **Heartbeat + watchdog**: heartbeat enquanto roda; watchdog reconcilia
      jobs `running` órfãos (sem heartbeat) → reenfileira/falha
- [x] Ciclo start→run→parse→end gravando no banco (claim/finish + persist de
      credentials/tried/existent/tenant + merge de auditoria)
- [x] Streaming do console para `job_logs` (sink ao vivo)
- [~] Controle de campanha: iniciar/cancelar (via ctx) ok; **pausar** pendente
- [ ] Encerramento gracioso (sinais) parando containers em voo (como `tini`/trap)

---

## 6. Gestão de hosts Docker e pools (Fase 4)

- [x] CRUD de `docker_hosts` no store (local socket / remoto tcp/http + TLS)
- [x] **Health-check** (`pkg/hostmgr`): ping ao daemon (versão) + imagem
      disponível → atualiza status no banco
- [x] **Build/ensure da imagem** do sprayer em qualquer host via API Docker,
      **contexto embarcado** (`docker/embed.go`, sem bind-mount) — `EnsureImage`
- [x] CRUD de `spray_pools` no store (concorrência, delays, Tor, proxy,
      include/exclude de hosts)
- [x] UI de hosts/pools + health-check **periódico** (ticker a cada 2min no
      `cmd/web`, ping + presença de imagem, sem build)
- [x] **Config → Docker**: tela de config dos hosts + **build das imagens** no
      host, nomeadas versionadas `shadowspray/<função>:<versão>` (reaproveitadas
      por versão); lista imagens `shadowspray/*` e **pergunta p/ remover antigas**
      (`host_build`/`host_images`/`host_remove_image`)
- [x] **Dependabot**: bumps Go aplicados (sqlite 1.63, pflag 1.1); frontend
      validado no Docker; majors do front (Tailwind v4, Vite 8, Vitest 5,
      plugin-react 6) **adiados** (breaking; exigem migração)

---

## 7. API criptografada + endpoints (Fase 5)

- [x] Server agnóstico de domínio: `api.Dispatcher` plugável; handshake ECDH +
      envelope AES-GCM + login/MFA/sessão **mantidos** do NullOps
- [x] `pkg/sprayapi` (dentro do envelope): campanhas (CRUD + create c/ preparer +
      start/cancel), jobs (list/retry), resultados (cred/tried/tenant/utilização),
      console (tail/global), audit (list/instances), docker-hosts (CRUD + check),
      spray-pools (CRUD), settings; `cmd/web` religado ao orquestrador
- [x] Export **XLSX** (válidas + todas as tentativas) e **pause** de campanha
- [x] **Gráficos do Dashboard** (recharts): donut de jobs por status + área de credenciais/dia (`dashboard_stats`); export CSV já feito
- [ ] **Long-poll** de eventos de job sobre o canal criptografado (status,
      progresso, novas creds) — reusa a infra dos pads
- [x] Preservar auth/MFA/sessão/throttle/trusted-proxy herdados

---

## 8. Front-end estilo ShadowIndex (Fase 6)

Portar o shell e o visual do shadowindex, **trocando a camada de transporte**
(axios puro → envelope criptografado; WebSocket → long-poll criptografado).

- [x] Trazer `components/ui` (shadcn new-york, neutral), `Layout`, contexts,
      hooks, i18n (EN/PT-BR), tema claro/escuro, sonner, recharts
- [x] **Camada de API**: reusa o client WebCrypto (`lib/api.js` → `call(action,
      payload)` sobre o envelope ECDH/AES); `lib/ss.js` (`useCall`) + console por
      **long-poll** cifrado (`console_global`/`console_tail`)
- [x] Shell: `AppLayout` (sidebar agrupada + tema + logout), `App.jsx` (rotas +
      gate de auth), páginas Dashboard, Campanhas (+nova +detalhe), Jobs,
      Console, Credenciais, Tentativas, Tenant, Hosts, Pools, Auditoria,
      Webhooks, Configurações
- [x] Verificação no browser + build Vite (feito no ambiente do usuário/CI; node
      indisponível no sandbox atual)
- [x] Sidebar/rotas do ShadowSpray:
  - [x] **Dashboard** (resumo: campanhas ativas, jobs por status, creds achadas,
        IPs usados, timeline) — recharts
  - [x] **Campanhas** (listar/criar/detalhe; wizard: users/passwords/creds +
        domínio + min/max linhas + pool)
  - [x] **Jobs** (cards de status + tabs por fila + badges + retry/cancelar +
        auto-refresh; padrão `GitCloneJobs`)
  - [x] **Console** (output do Docker estilo Jenkins): visão **por job** e
        **global** (todos os containers em execução), streaming ao vivo pelo
        long-poll cifrado, com `docker_instance_id` por linha
  - [x] **Resultados** (Credenciais válidas, Tried logins, Existent users +
        export CSV/XLSX)
  - [x] **Tentativas** (tracking de cada tentativa de senha): colunas username
        (email), password, data/hora, status e external IP, com **busca** e
        filtros (sobre `ListTriedLogins`)
  - [ ] **Enumeração de usuários** (jobs `user-enum`: válidos/inexistentes,
        escolha de método e perfil direto/Tor)
  - [x] **Tenant O365** (recon: lançar enumeração + visualizar/`tenant_info`
        armazenado por domínio)
  - [x] **Hosts Docker** (CRUD + health + build de imagem)
  - [x] **Spray Pools** (CRUD — adaptação do ScanPools)
  - [ ] **Utilização** (tabela por IP de origem / janela de uso)
  - [x] **Configurações** (gerais, notificações, Tor/proxy) + **Auditoria**
  - [x] **Config Geral**: processadores (dockers) simultâneos, credenciais
        (user/password) por docker, e **gate anti-lockout** (máx. N senhas
        distintas por usuário por janela, ex. 3 em 24h) — edita as chaves
        `spray.*` em `app_settings`
  - [x] **Aparência/branding** (igual ao shadowindex): logo + favicon (URL ou upload), alinhamento da logo e **cor do item ativo** da sidebar, configuráveis em Configurações → Aparência
        **alinhamento da logo** (esquerda/centralizada/direita) e **cor do item
        selecionado** da sidebar. Aceita **URL externa** OU **upload** (upload
        tem precedência); mudanças de URL/cor/alinhamento aplicadas no "Salvar",
        uploads aplicados na hora
- [x] Layout **idêntico ao shadowindex**: header (logo w-52) + sidebar colapsável
      (w-52/w-16) com accordion + flyout; main p-6; **toda tela 100% da largura**;
      **formulários em páginas** (não modais); **confirmações em modal próprio**
      (`useDialog`)
      `p-6`; raiz de página = `space-y-6`, sem `p-6`/`w-full`/container próprio)
- [x] **Branding server-side**: uploads em `<data-dir>/branding` servidos por rota `/branding/`; valores em `app_settings` (`branding.*`); `UiSettingsContext` aplica logo/favicon/cor em runtime
      arquivos enviados (logo/favicon) ficam em `<data-dir>/branding` e são
      servidos por rota própria (fora do bundle embarcado); os valores (URLs,
      alinhamento, cor) ficam em `app_settings` (`branding.*`). Favicon/logo/cor
      aplicados no `index.html`/Layout em runtime a partir das settings
- [x] Build do front primeiro → `assetpack` (embed+ofuscação) → `go build`

---

## 9. Notificações / Webhooks (Fase 7)

Engine de webhook configurável para alertar sistemas externos ao identificar
uma credencial válida.

- [x] CRUD de `webhooks` com:
  1. [ ] **Destinatários** (um ou mais) em UI **estilo chips**
  2. [ ] **URL** de destino
  3. [ ] **Template/tipo de POST** selecionável: `application/json`,
         `application/x-www-form-urlencoded`, custom (raw body + content-type)
  4. [ ] **Variáveis** interpoladas no corpo/URL/headers: `{username}`,
         `{password}`, `{domain}`, `{ip}`, `{campaign}`, `{instance}`,
         `{recipient}` (um envio por destinatário)
  5. [ ] **Headers customizados** (lista chave/valor, estilo chips): ex.
         `Authorization: Bearer ...`, `X-Api-Token: ...`. Cada header tem flag
         **`secret`**: quando marcado, o valor é **mascarado na UI** (nunca
         reexibido) e só é enviado no request
  6. [ ] **Teste de envio** (botão na UI) com dados de exemplo e retorno do
         status/resposta
- [x] Engine de disparo (`pkg/webhook`): no `persist()` do orquestrador (hook
      `Notifier`), ao inserir credencial válida renderiza o template por
      destinatário e faz a requisição (json/form/custom)
- [x] Toda chamada de webhook entra na **trilha de auditoria** (`external_calls`,
      provider `webhook`) com headers secret **mascarados**
- [x] Headers com flag `secret` (mascarados na UI via `webhook_list`);
      enable/disable por webhook; CRUD + **teste de envio** (`webhook_test`)
- [x] Compatível com uso legado (Discord `payload_json`, "Attendant") via custom
- [ ] Resumo final da campanha (exec_info + valid_logins) opcional por webhook (Fase 6)

---

## 10. Build, distribuição e qualidade (Fase 8–9)

- [x] Adicionar dep do Docker SDK ao `go.mod`; manter binário único com front
      embarcado
- [ ] Makefile: build do front → assetpack → cross-compile; alvo para a imagem
      do sprayer (TrevorSpray)
- [x] **Dockerfile** (build da fonte: front → assetpack+pepper → go build
      estático) + **docker-compose com Docker-in-Docker** (serviço `dind`
      privilegiado; o host local do app aponta p/ o daemon aninhado via
      `DOCKER_HOST`); `.env` (toggles não-secretos, versionado); `.dockerignore`
- [ ] CI (GitHub Actions): gofmt/vet, `go test -race` + cobertura, testes do
      front (vitest), build, smoke test, gosec/secret-scan; release multi-plataforma
- [x] Testes Go: preparador/dedup, parser de resultados, orquestrador (retry/
      watchdog/heartbeat), runner Docker (mock do SDK), schema/migrations,
      utilização; HTTP tests sob canal criptografado; herdados (crypto, auth,
      MFA, sessão, lockout)
- [ ] Testes de front: camada de cripto/envelope, long-poll, rotas, filtros de job
- [ ] Validação ponta-a-ponta no browser (login, criar campanha, rodar contra um
      host Docker de teste, ver jobs/resultados ao vivo, i18n, sem erros de console)

---

## 10.1 Dependências externas baixadas do GitHub (binário enxuto)

Para não inflar o `.exe`, as dependências externas (código Python, Dockerfile,
scripts do container, etc.) **não ficam embarcadas** no binário: são baixadas do
GitHub a partir da **mesma release do app**.

- [x] Download do archive da release correspondente à versão do app
      (`pkg/depsfetch`): tag `v<versão>.zip` → **fallback** main (`.../heads/main.zip`)
- [x] **Cache incondicional em `~/.shadowspray/cache`** (HOME, não o cwd) —
      reaproveitado entre instâncias; extrai `docker/trevorspray/` (zip-slip safe)
- [x] `hostmgr.Check` usa o contexto baixado/cacheado; **embed vira último
      fallback offline** (`dockerassets`)
- [x] TLS do GitHub (https), User-Agent genérico (sem dados do usuário), caps de
      tamanho; testado com httptest
- [ ] Verificação de integridade (checksum da release) — futuro

---

## 11. Riscos / decisões em aberto `[!]`

- [!] Imagem do sprayer precisa estar **presente em cada host Docker remoto**
      (build remoto vs. registry): definir estratégia de distribuição da imagem
- [!] Execução Tor em cada job adiciona ~120s de bootstrap: avaliar container Tor
      persistente por host vs. por job
- [!] Legalidade/ética: deixar explícito no README e na UI que é ferramenta para
      **testes autorizados**; trilha de auditoria obrigatória
- [!] Confirmar versão/licença do TrevorSpray e compatibilidade do contrato de
      saída (nomes de arquivos) usados pelo parser
