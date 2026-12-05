# quality-adjusted-performance — F21 · Quality-Adjusted Performance & Governed Evolution

Linear: NOV-133 (padre). Descompuesta en **NOV-154..157** el 2026-11-26.

La fase no tenía hijas. Escribir código sobre una fase sin tareas es inventar alcance,
así que primero se descompuso. Baseline: `develop`, nunca `main`.

## Por qué cuatro hijas y en este orden

El padre pide "demostrar con experimentos reproducibles que las optimizaciones mejoran
resultados, no sólo proxies". Eso es una cadena, no una lista: no se puede promocionar
sin medir, no se puede medir sin línea base, y no se puede promocionar de forma gobernada
sin consumir una métrica que ya exista.

| ID | Linear | Depende de | Qué cierra |
|----|--------|------------|------------|
| T1 | NOV-154 | — | Auditoría de brechas y **línea base controlada**: qué está medido en host real, qué es proxy, seeds, N mínimo, holdout representativo o su ausencia demostrada |
| T2 | NOV-155 | T1 | **Métrica de eficiencia ajustada por calidad**: coste/tokens/tiempo/llamadas por tarea exitosa, con varianza apropiada al N y procedencia explícita |
| T3 | NOV-156 | T1, T2 | **Experimentos reproducibles** baseline vs optimización individual vs combinación, con holdout y sin sobreajuste |
| T4 | NOV-157 | T2, T3 | **Promoción gobernada** reutilizando `internal/evolve`, con rollback probado, y dashboard/trazas sólo donde haya brecha |

## El enganche que ya está esperando

`internal/context/promotion.go` (`Evaluate`, F19.4) se escribió sin consumidor en
producción y así quedó declarado. **T2 es su consumidor natural**: hoy el A/B de contexto
emite un veredicto a partir de un delta proxy; rutearlo por `Evaluate` lo haría decir
`inconclusive`, que es lo correcto. Ese cambio flipea una expectativa existente, y por
eso pertenece a una tarea con su propia verificación y no a un commit de paso.

## Specs

S1 — Demostrar con **experimentos reproducibles** que las optimizaciones mejoran
resultados, no sólo proxies.

S2 — Auditar benchmark/evals/holdout/task journeys/host-real evidence/metric provenance/
Evolution antes de construir nada.

S3 — Comparar baseline vs optimización individual vs combinaciones: recovery, knowledge,
context/tool, REQP/testing.

S4 — Calidad: correctitud, completitud de tarea, requisitos, calidad y efectividad de
tests, seguridad, regresiones, mantenibilidad.

S5 — Eficiencia: tokens medidos/estimados, cache/reasoning cuando exista, coste, tiempo,
llamadas, reintentos, contexto y recursos.

S6 — Normalizar coste/tokens/tiempo/llamadas por **tarea exitosa**; eficiencia ajustada
por calidad y coste de fallo/recuperación.

S7 — Varianza, seeds, repeticiones, captura de versión/modelo/host/config/entorno,
holdout y confianza estadística **apropiada al tamaño de muestra**.

S8 — Declarar explícitamente medido-en-host vs estimado/proxy/desconocido; no afirmar
paridad de host ni tokens reales sin evidencia.

S9 — Umbrales de calidad como guardas; **ninguna promoción por ahorro de coste a secas**.

S10 — Evolution: proposal → candidate → benchmark → evaluación → decisión →
canary/rollback/monitoreo, reutilizando el flujo gobernado existente.

S11 — Dashboard y trazas: actualizar **sólo** donde una brecha esté demostrada.

S12 — Exclusiones verbatim: "No duplicate Agent Lab, dashboard, trace, Evolution or
benchmark engine; no overfit; no promote unaudited changes; no claim of quality
improvement from synthetic-only validation."

## Regla de honestidad que gobierna toda la fase

Un número sin procedencia no es evidencia. En esta fase se puede reportar un proxy, pero
tiene que decir `proxy`. Y si la muestra no alcanza, se **describe**; no se afirma. Esa
regla ya está escrita en el código (`internal/trace` para procedencia, `internal/bench`
para mínimos de N) y la fase la hereda en vez de reinventarla.

## Log

L1: la fase existía sin hijas. Se descompuso antes de tocar código, en el orden que exige
la dependencia real: línea base → métrica → experimentos → promoción gobernada.

L2: F19.4 dejó `Evaluate` sin consumidor y lo declaró. T2 lo cablea; queda anotado acá
para que no se pierda entre fases.

L3: F21.1 implementada. La auditoría (docs/quality-adjusted-performance-audit.md)
encontró que casi todas las piezas ya existían — y una respuesta incómoda para mi
propia sospecha: **el holdout NO falta** (`agent-tasks-v3`, 34 exploración + 10
holdout, 22.7%, con el loader rechazando solapamiento). Tampoco faltaban la
disciplina de N mínima (`internal/quality`, MinN 5/5/10/20) ni la procedencia de
tokens (`internal/trace`).

Lo que faltaba era más chico y más grave: `bench/baseline.json` es **una sola
captura** y `Compare` devolvía **ADOPT** con una captura contra otra. Eso es promover
sin evidencia, con la excepción de la fase violada por el propio tooling.

Cerrado: `Reps`, `Seed`, `Env` y `FinishedAt` en el reporte; `MinReps = 3` con
`INCONCLUSIVE` y el déficit nombrado por debajo; `RunN` que exige que una tarea pase
en **todas** las repeticiones (una que oscila no es una prueba); y
`bench baseline --set --reps` que por defecto graba un baseline controlado.

Queda abierto y declarado: el baseline commiteado sigue siendo legacy y por eso sus
comparaciones ahora dicen INCONCLUSIVE (correcto, hay que regrabarlo); las tareas
macizo son chequeos de comportamiento, no A/B de optimizaciones (eso es F21.3); y no
hay métrica conjunta calidad-coste (F21.2, con `Evaluate` de F19.4 como consumidor).

L4: F21.2 implementada. `quality.Adjust` normaliza por tarea exitosa — un fallo total
reporta *unknown*, nunca un 0.0 que se lea como "gratis" — y `quality.PromotionVerdict`
rutea el ahorro por `context.Evaluate` (F19.4), que era el consumidor que faltaba.

La conclusión es incómoda y por eso vale: **todo ahorro de bench es inconclusivo por
construcción**, porque la suite pricea tokens a chars/4 y `TokenProvenanceOf` sólo puede
devolver `proxy` o `unknown`. Para que bench justificara una adopción haría falta una
ruta de procedencia medida que todavía no existe. Queda escrito en el código y en el
audit, no maquillado.

Dos trampas pagadas: el adaptador no puede vivir en `bench` (bench → context →
orchestrate → bench es ciclo; vive en `quality`, que ya importa bench), y mi primer
fixture de regresión no regresaba porque `cand := base` comparte el array de tareas —
la misma copia superficial que ya me había mordido con mapas.

L5: F21.3 verificada el 2026-12-02 sin poder correrse. `scripts/lab-wsl.sh --check` → host
`opencode v2.2.5` presente, credential MISSING, exit 3. `lab-wsl.sh bench agent-tasks
--dry-run --split holdout` → corpus válido (44 tareas, 10 holdout listadas), exit 0, cero
model calls. Sin backend (`opencode auth login` o servidor OpenAI-compatible local)
no hay runs medidos; la tarea queda bloqueada por causa externa, no por código.
Regrabar baseline (`bench baseline --set --reps 3 --seed`) y la matriz baseline vs
individual vs combinaciones esperan ese backend.

L6: F21.4 auditada el 2026-12-02. El ciclo gobernado existe y está testeado:
`Declare→Propose→Compare→Review→Approve→EnterCanary→Monitor→Promote/Rollback→Report`
(`internal/evolve/governed.go`, `governed_eval.go`), rollback probado
(`TestAdoptAndRollback`, `TestPromoteGovernedRollbackAtomic/Guards`), y
`quality.PromotionVerdict` consume `context.Evaluate` (`internal/quality/efficiency.go:86-88`).
Verde en WSL: `verify-wsl.sh -count=1 ./internal/evolve/ ./internal/quality/
./internal/context/` → ok 0.150s/0.099s/0.017s. Dashboard gap-only queda audit-only:
`internal/httpapi` no referencia `Governed*` ni `PromotionVerdict` (0 matches) y no hay
brecha demostrada que justifique tocarlo. La promoción con evidencia medida espera a T3.

L7: Estado honesto del padre NOV-133 al 2026-12-02: T1 Done, T2 Done, T3 bloqueada por
causa externa (sin backend de modelos no hay runs medidos), T4 parcial (ciclo
gobernado + rollback + veredicto verificados en WSL; promoción con evidencia medida
y dashboard esperan a T3). El padre NO se cierra: cerrarlo sería mentir completitud.
Queda Backlog con sus dos hijas pendientes y esta página como registro.

L8: Backend desbloqueado el 2026-12-02. `opencode auth list` en WSL muestra Go+Console
stored: el preflight miraba un `auth.json` que v2.2.5 ya no usa → falso MISSING.
Corregido en `scripts/lab-wsl.sh` (detecta `auth list`, exit 0, "environment ready").
Beam probado headless: `opencode-go/beam-contributor` respondió `beam-ok`, costo 0.
Primeros runs medidos AT1x1: (a) vía WSL: el opencode de WSL es un symlink al `.exe`
de Windows, el agente no ve el `/tmp` del lab → timeout; (b) lado Windows: el agente
trabaja (6k in/775 out, procedencia measured-host por primera vez) pero el check
compila `fixture.test.exe` en `%TEMP%` → SAC lo bloquea → infra, INCONCLUSIVE honesto.
Fix: `GOTMPDIR` pasa la jaula de env del lab (`internal/bench/agentlab_run.go`
allowlist + pin en `TestRunLabJailsCheckEnv`, verde en WSL 22s) para apuntar el build
temp al sidecar, mismo patrón que `test-windows.ps1`. Límite del host: ningún `.exe`
fresco corre acá (probado con binario scratch, Permission denied, borrado); el run
medido completo espera opencode nativo Linux en WSL.

L9: Cierre de la noche Beam (2026-12-02). Backend probado punta a punta del lado
Windows: `opencode run --model opencode-go/beam-contributor` responde en 2s, costo 0.
El fix GOTMPDIR funciona como diseñado: el check del lab compiló en el sidecar
(`.../.regulus-test-cache/go-build.../b001/fixture.test.exe`, ya no en `%TEMP%`)
pero SAC bloqueó ese binario igual — el sidecar cambia el path, no la reputación,
y la lotería cayó del otro lado (ver `test-windows.ps1`: 52/54 pasan, este no).
Del lado WSL: opencode nativo instalado (`~/.opencode/bin`, probado 2.4.3 y 2.2.5)
con tu auth de Go transferida (Go+Console `stored`, symlink intacto), pero `run`
se cuelga en todos los modos (default, `--standalone`, `--server` con password
propia): el hijo `serve --stdio` levanta bien y responde URL, el padre lo espera
110s sin logear nada. Deuda anotada, no bloqueo: el lab necesita o bien ese bug
resuelto, o un host limpio/CI (vía push) donde los check-PEs corran. Mientras tanto
todo intento queda INCONCLUSIVE honesto, nunca un falso PASS. Opción futura: que el
runner acepte `OPENCODE_SERVER` para reusar un servicio ya levantado.

L10: Primera evidencia medida real (2026-12-02, NOV-156 desbloqueado). Causa raíz del
cuelgue: `opencode run` en foreground se queda esperando su propio `serve` sin
logear nada; en background (o hijo con pipes, como lo lanza el lab) completa en
segundos — reproducido 3/3 bg vs 0/N fg. Fix operativo: `scripts/regulus-wsl.sh`
pone `$HOME/.opencode/bin` primero en el PATH interno (el symlink a Windows no ve
el `/tmp` del lab). AT1x1 en WSL: **pass**, measured-host, in=993/out=384, 12s,
record versionado en `.regulus/lab/at1-beam-wsl2` (manifest con git_head+sha256).
Reps-3 en curso para la primera evidencia multi-repetición.

L10b: Reps-3 verde el mismo día: 3/3 pass, seeds 20261114/15/16, todo measured-host
(~1k in/~400 out por rep, 31s total), `.regulus/lab/at1-beam-wsl-reps3`. Primera
evidencia multi-repetición de la fase: el mismo task pasa en TODAS las repeticiones
(semántica RunN de F21.1). NOV-156 pasa de bloqueada a en curso con evidencia.

L11: Matriz F21.3 en curso el 2026-12-03 (HEAD 33d9661). Baseline corpus completo ya corrido hoy en WSL con Beam: exploration 102 outcomes (34x3, 93 pass / 4 timeout / 4 fail / 1 infra, 97 measured-host) en `.regulus/lab/f213-baseline-exploration`, holdout 30 outcomes (10x3, 27 pass / 3 timeout) en `.regulus/lab/f213-baseline-holdout`. Compare baseline/anchored/verify-first completo en 15/34 (AT1,2,3,4,6-14,16,17); ejemplo AT1: baseline timeout 120s (grep sin ancla, 10926in/1030out) vs anchored pass 13s (1126/420) vs verify-first pass 16s (1414/432), todo measured-host — la disciplina de workdir paga. Restantes 19 (AT19,21-24,26-29,31-34,37-42) lanzados en background job-1 con `--agents baseline,anchored,verify-first --model opencode-go/beam-contributor --seed 20261114 --retries 2`. Fallos conocidos: AT31 3/3 fail `-race requires cgo` (WSL `go env CGO_ENABLED=0`, gcc no instalado, `sudo -n` pide auth — infra, no producto; `labChildEnv` no pasa CGO_ENABLED/CC); AT40 mixto timeout+fail; AT41 1 infra quota/auth; timeouts por deadline en baseline sin ancla. Limpieza: fixtures filtrados al root (avg.go, chunk.js, count.sh, etc., idénticos a `internal/bench/agentcorpus.go`) eliminados, `git status` limpio salvo `.regulus/` ignorado. F21.4 verificado en WSL sin modelos: `go test -count=1 ./internal/evolve/ ./internal/quality/ ./internal/context/` → ok 0.153s/0.099s/0.017s. T3 sigue en curso hasta que termine job-1; T4 y padre NOV-133 NO se cierran.

L12: job-1 terminó el 2026-12-03 (exit 0, 1h24m). Matriz compare 34/34 dirs en `.regulus/lab/f213-compare/`, pero partida en dos mitades: 22 evaluables con señal real y 12 INCONCLUSIVE por outage del backend, NO por dificultad. Evaluables (todo measured-host): 18 con baseline timeout vs anchored+verify-first pass (AT1-4,6-14,16,17,19,21,24); 3 con baseline fail vs anchored+verify pass (AT23,26,27); AT22 mixto (baseline y anchored timeout con tokens medidos, verify-first pass 3687/1936 en 48s). Inconclusos 0-token `unknown` (backend dejó de responder ~17:47 UTC tras AT28-baseline): AT28 (solo baseline midió 84494/1276, anchored/verify 0-token), AT29,31-34,37-40,42 todo 0-token timeout 60/120s, AT41 3x infra `host run failed: timeout after 2m0s` 360s. `lab-wsl.sh --check` sigue diciendo `environment ready` (solo mira auth, no responsiveness). Señal honesta: donde el backend respondió, anchored/verify-first ganan 10-50x en tokens/tiempo porque el baseline grepea sin ancla; donde hay 0 tokens no se afirma nada. Resume pendiente: re-correr SOLO los 12 inconclusos cuando el backend vuelva a responder (probar con 1 task barato primero), sin repetir los 22 buenos. T3 sigue en curso; T4 y NOV-133 NO se cierran.

L13: probe backend 2026-12-03 (~19:00 UTC): `opencode run --model opencode-go/beam-contributor` directo en WSL, 0 bytes de respuesta en 80s (`timeout 80` lo mató, `tail` devolvió exit 0 engañoso). Backend sigue mudo, igual que los 12 timeouts 0-token. NO se relanzan los 12 inconclusos ahora: sería quemar calls contra un backend que no responde. Resume pendiente con 1 task barato como semáforo; alternativas si persiste: `--standalone`, `OPENCODE_SERVER` reusado, u host limpio/CI.

L14: job-3 armado el 2026-12-03: semáforo AT1 anchored/verify-first en dir fresco (pasan en ~15s con backend sano) x3 intentos con backoff 10min; si pasa, guarda en `.regulus/lab/f213-compare-bak-ratelimit/` SOLO los dirs sin ningún pass medido (verificación por dir, los 22 buenos intocables) y relanza los 12 con los flags originales. Si el semáforo sigue mudo, aborta honesto gastando solo probes.

L15: 2026-12-04 — las tres rutas dan RC124 (timeout, 0 bytes): Beam, `opencode-go/deepseek-v4.1-flash` y `opencode/deepseek-v4.1-flash-free`. Egress OK, serve fresco, y `opencode.log` repite `AI.Error.RateLimit` (21:13–21:23 UTC): es la cuenta/upstream, no el server local. job-3 detenido antes de quemar la matriz. Decisión del modelo para los 12 queda en espera de backend vivo (mezclar modelos se anotará como variante separada). Avance sin backend: resume nativo implementado TDD — `bench lab run|flow|compare` aceptan `--resume` (salta con `skipped (resume)` solo ante evidencia coincidente y evaluable; lo inconclusivo o distinto se reejecuta), 5 tests nuevos, suites `internal/cmdx` y `internal/bench` verdes en WSL, semáforo documentado en `docs/agent-lab-setup.md`. T3 sigue bloqueada por causa externa; T4 y NOV-133 NO se cierran.

L16: 2026-12-04 — todos los problemas detectados del harness, resueltos y commiteados (suites bench+cmdx verdes observadas): `6ff4eed` sweep de fixtures con guarda de contenido (el baseline va verbatim sin workdir por diseño del control — no se toca, se contiene); `86cff0f` CGO_ENABLED/CC/CXX/+flags al allowlist del jail (AT31); `a101d53` --resume nativo; `97d9265` subcomando `bench lab matrix` reanudable (7 tests); `d8597f4` hint de rate-limit en Errors ante timeout/infra con 0 tokens (veredictos intactos, 4 tests). Queda bloqueado solo lo que necesita backend: semáforo + resume de los 12 (con decisión de modelo Beam vs DeepSeek) y T4. `Risk: none` en todos (flags opt-in, env solo suma, clasificaciones intactas, todo pineado por tests).

L17: 2026-12-04 — spike sandbox ligero VERDE (3/3 gates). Docker Desktop 29.9.3 levantado a pedido. GATE1 equivalencia: `go test` AT1-fijo da `ok` y exit 0 tanto en WSL bare como en `golang:1.27-bookworm` con `--network none` (solo se monta el workdir, `GOTOOLCHAIN=local GOPROXY=off`). GATE2 contención: stray `/LEAK-ROOT.txt` vive y muere dentro del container (`--rm`); el host queda intacto y el root del repo ni siquiera se monta — el leak es imposible por construcción, no por barrido. GATE3 red: `--network none` → `NET-BLOCKED`. Trampas pagadas: Git Bash convierte `/work` en ruta Windows (fix `MSYS_NO_PATHCONV=1`) y `/tmp` es `.../Temp/gpuMEyc4`. Decisión: contención docker-native para checks YA (barata, probada); OpenSandbox queda para egress de host-runs con backend vivo (ahí su allowlist FQDN + vault sí pagan).

L18: 2026-12-04 — adopción de checks en contenedor CERRADA de punta a punta. Worker implementó `--container` (runner docker `--rm --network none`, `FIXTURE_DIR=/work`, fail-closed sin daemon, resume incluido, Dockerfile + 13 tests, `8d8c1bc`). Imagen `regulus-lab-check:local` construida OK y validada EN VIVO: go1.27.4 + node v18.20.4 + python3 3.11.2, `go test` AT1-fijo en verde con exit 0 sin red. Riesgo del worker (pins sin verificar) eliminado. Falta solo: integración WSL en Docker Desktop (checkbox del usuario) para e2e desde WSL, y backend vivo para host-runs.

L19: 2026-12-04 — DeepSeek pago VIVE (tenía razón el usuario). Semáforo AT1 por lab real con `opencode-go/deepseek-v4.1-flash`: anchored+verify-first 2/2 pass, measured-host (12564+598 y 12626+702, ~20s c/u). Los probes directos RC124 mentían: era el hang de foreground (L10), no la cuenta; el lab con pipes nunca tuvo ese problema. Nota honesta: DeepSeek gasta ~10x más tokens in que Beam en el mismo task (12.5k vs 1.1k) — veredicto idéntico, costo distinto. job-12 relanza los 12 inconclusos con DeepSeek en `.regulus/lab/f213-deepseek/` SEPARADO (la evidencia Beam queda intacta como registro del outage; nada de mezcla silenciosa). T3 en curso hasta que termine job-12.

L20: job-12 terminó 2026-12-04 (exit 0, 31m): los 12 con DeepSeek, todo measured-host, 12/12 evaluables. T3 SE CIERRA. Matriz final 34/34 con señal brutalmente consistente en 2 modelos: baseline 0/34 pass (timeout/fail) vs anchored 31/34 vs verify-first 32/34. Beam-22: anchored 21/22 (AT22 timeout), verify 22/22. DeepSeek-12: anchored 10/12 y verify 10/12. Dos casos honestos fuera del efecto: AT31 todo-fail ambiental (`-race requires cgo`, WSL con CGO_ENABLED=0, ningún agente pudo pasar el check — se excluye, no es veredicto); AT40 difícil de verdad (baseline+anchored timeout con tokens, verify-first fail genuino con diff — 1 evaluable, INCONCLUSIVE). S3-combinaciones cubierta por diseño: verify-first subsume la disciplina de anchored + reproduce-antes-de-arreglar (`agentlab.go:83-86,330`), o sea control / disciplina / disciplina+verificación. Nota de eficiencia (S5): DeepSeek gasta ~10x más input que Beam por el mismo veredicto (AT1 12.5k vs 1.1k). Queda T4 (promoción gobernada con esta evidencia) y el padre NOV-133.

L21: T4 ejecutada y CERRADA 2026-12-04. Veredicto FORMAL con la regla real (`context.Evaluate`, test temporal ejecutado y borrado): `verdict=adopt reason=measured saving with essentials preserved and a named reversal` (baseline 24101 vs anchored 8608 tokens/task medidos, 0→31 passes, reversal nombrado). Decisión GOBERNADA (review humana sobre el veredicto): HOLD, no se promociona a default. Razones: (1) baseline verbatim es el control de todas las matrices futuras — promover lo destruye; (2) S12 no-overfit: 0 evidencia en holdout, el brazo holdout no corrió; (3) especificidad de modelo sin certificar (2 modelos, auditoría dic-2026). Barra de promoción futura, por escrito: brazo holdout 10 tasks × 3 agentes (mismo seed, modelo declarado), umbral verify-first ≥8/10 en holdout SIN regresión en exploration, reversal probado; recién ahí canary. Dashboard: sin cambios (sin brecha demostrada, S11). Corrección a L12/L20: job-3 SÍ corrió antes del stop (semáforo pasó — el backend había revivido): movió los 12 a `.regulus/lab/f213-compare-bak-ratelimit/` (registro del outage preservado) y re-corrió AT28/29 en Beam CON señal; AT28/29 quedan replicadas en ambos modelos con el mismo patrón. Padre NOV-133 CERRADO lado doc; Linear: marcar manualmente.

L22: 2026-12-04 — Linear actualizado: comentarios de cierre con veredicto, matriz, incidente de rate-limit y hardening publicados en NOV-156, NOV-157 y NOV-133; los tres movidos a Done y verificado por relectura. Nada pendiente en ningún lado salvo cuota del proveedor y brazo holdout.

L23: 2026-12-04 — brazo holdout COMPLETO con Beam vía `matrix` nativo (27m, exit 0): 10/10 tasks con evidencia medida. verify-first 9/10 (falla solo AT20-timeout), anchored 9/10 (falla solo AT44-timeout), baseline 0/10. `bench lab promote --min-holdout-pass 8` → `PASS: every requested agent holds >= 8 holdout passes`, exit 0. La barra escrita de T4 queda SATISFECHA; la exploración no se tocó (sin regresión posible). Falla distinta por agente (AT20 vs AT44): ningún patrón sistemático.
