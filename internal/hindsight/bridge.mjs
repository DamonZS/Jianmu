import { createInterface } from 'node:readline';
import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { mkdirSync, writeFileSync } from 'node:fs';
import { homedir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';
import { HindsightServer } from '@vectorize-io/hindsight-all';

process.env.HINDSIGHT_CONFIG = join(homedir(), 'gateway-projects.json');
const { toolTemplate, toDshParameters } = await import(new URL('./jianmu-dsh.mjs', import.meta.resolve('@vectorize-io/hindsight-coding-agents/dsh')));

const workspaces = new Map();
const mapPathToBank = Object.create(null);
const instanceName = 'jianmu-' + createHash('sha256').update(homedir()).digest('hex').slice(0, 16);
let server;

async function start({ url, model, consolidate, reflect, port, embedding, reranker, localDecision }) {
  process.env.HINDSIGHT_EMBED_DAEMON_STARTUP_TIMEOUT = '420';
  const local = new HindsightServer({
    profile: 'jianmu', port: Number(port), embedVersion: '1.4.1', readyTimeoutMs: 180000,
    env: {
      HINDSIGHT_API_LLM_PROVIDER: 'openai', HINDSIGHT_API_LLM_BASE_URL: url,
      HINDSIGHT_API_LLM_MODEL: model, HINDSIGHT_API_LLM_API_KEY: 'jianmu-hindsight',
      HINDSIGHT_API_DATABASE_URL: `pg0://${instanceName}?data_dir=` + encodeURIComponent(join(homedir(), 'database')),
      HINDSIGHT_API_HOST: '127.0.0.1',
      HINDSIGHT_API_ENABLE_BANK_LLM_HEALTH: 'true',
      HINDSIGHT_API_WORKER_ENABLED: 'true',
      HINDSIGHT_API_SKIP_LLM_VERIFICATION: 'true',
      HINDSIGHT_API_LLM_PROMPT_CACHE_ENABLED: 'true',
      HINDSIGHT_API_DECISION_MODEL_BASE_URL: new URL(url).origin,
      HINDSIGHT_API_DECISION_MODEL_API_KEY: 'jianmu-hindsight',
      HINDSIGHT_API_DECISION_MODEL_MODEL: localDecision ? 'hs-decide-1-flash' : 'pangu-local',
      HINDSIGHT_API_DECISION_MODEL_PROVIDER: localDecision ? 'typesafe' : 'openai',
      ...(localDecision && { HINDSIGHT_API_DECISION_MODEL_TOKENIZER: 'cl100k_base', HINDSIGHT_API_DECISION_MODEL_MAX_REQUEST_TOKENS: '54000' }),
      HINDSIGHT_API_RECALL_DECISION_MODEL_PROVIDER: 'none',
      HINDSIGHT_API_REFLECT_USE_DECISION_MODEL: localDecision || 'false',
      HINDSIGHT_API_MENTAL_MODEL_REFRESH_USE_DECISION_MODEL: localDecision || 'false',
      HINDSIGHT_API_MENTAL_MODEL_DELTA_USE_DECISION_MODEL: 'true',
      HINDSIGHT_API_CONSOLIDATION_LLM_MODEL: consolidate,
      HINDSIGHT_API_REFLECT_LLM_MODEL: reflect,
      HINDSIGHT_API_MENTAL_MODEL_REFRESH_LLM_MODEL: consolidate,
      HINDSIGHT_API_RETAIN_LLM_EXTRA_BODY: '{"jianmu_task":"retain"}',
      HINDSIGHT_API_CONSOLIDATION_LLM_EXTRA_BODY: '{"jianmu_task":"consolidation"}',
      HINDSIGHT_API_REFLECT_LLM_EXTRA_BODY: '{"jianmu_task":"reflect"}',
      HINDSIGHT_API_MENTAL_MODEL_REFRESH_LLM_EXTRA_BODY: '{"jianmu_task":"page"}',
      HINDSIGHT_API_RETAIN_CHUNK_SIZE: '6000',
      HINDSIGHT_API_RETAIN_LLM_MAX_CONCURRENT: '2',
      HINDSIGHT_API_CONSOLIDATION_LLM_MAX_CONCURRENT: '2',
      HINDSIGHT_API_RETAIN_LLM_MAX_RETRIES: '1',
      HINDSIGHT_API_CONSOLIDATION_LLM_MAX_RETRIES: '1',
      HINDSIGHT_API_CONSOLIDATION_MAX_ATTEMPTS: '2',
      HINDSIGHT_API_EMBEDDINGS_LOCAL_MODEL: embedding,
      HINDSIGHT_API_RERANKER_LOCAL_MODEL: reranker,
      HINDSIGHT_API_KB_EMBEDDINGS_PROVIDER: process.env.HINDSIGHT_API_KB_EMBEDDINGS_PROVIDER || 'local',
    },
  });
  const previous = await liveness(local);
  if (previous === 'port') return 'port';
  if (previous === 'alive') {
    await local.stop();
    const deadline = Date.now() + 15000;
    while (await liveness(local) !== 'down') {
      if (Date.now() >= deadline) return 'port';
      await delay(250);
    }
  }
  server = local;
  try {
    await server.start();
  } catch (error) {
    if (/port busy|address already in use|port \d+ is in use/i.test(error.message)) return 'port';
    if (/did not become ready|timed out|startup timeout|failed to start \(timeout\)/i.test(error.message)) return 'timeout';
    return 'startup';
  }
  process.env.HINDSIGHT_SERVER_MODE = 'self-hosted';
  process.env.HINDSIGHT_API_URL = server.getBaseUrl();
  process.env.HINDSIGHT_AUTO_UPDATE = 'false';
  writeFileSync(process.env.HINDSIGHT_CONFIG, JSON.stringify(promptConfig), { mode: 0o600 });
  process.env.HINDSIGHT_BANK_ID_TEMPLATE = 'jianmu::{project}';
  return 'ready';
}

async function liveness(service) {
  const response = await fetch(service.getBaseUrl() + '/health/live', {
    signal: AbortSignal.timeout(2000), redirect: 'error',
  }).catch(() => null);
  if (!response) return 'down';
  const body = await response.json().catch(() => null);
  return response.ok && body?.status === 'alive' ? 'alive' : 'port';
}

function workspace({ bank, project }) {
  const root = project || join(homedir(), 'banks', bank);
  if (workspaces.has(root)) {
    const core = workspaces.get(root);
    if (core.bankId !== 'jianmu::' + bank) throw new Error('workspace changed');
    return core;
  }
  if (project) {
    mapPathToBank[project] = 'jianmu::' + bank;
    writeFileSync(process.env.HINDSIGHT_CONFIG, JSON.stringify({ ...promptConfig, mapPathToBank }));
  } else {
    mkdirSync(root, { recursive: true });
  }
  const instance = toolTemplate(root);
  if (!instance || instance.schemaOnly || instance.core.bankId !== 'jianmu::' + bank) throw new Error('no workspace');
  const { core } = instance;
  workspaces.set(root, core);
  void core.seedIfCold(root).catch(() => {});
  return core;
}

async function recall({ bank, banks, query }) {
  const url = server.getBaseUrl() + '/v1/default/banks';
  const options = { signal: AbortSignal.timeout(5000), redirect: 'error' };
  if (bank === 'all') {
    const list = await fetch(url + '?q=jianmu%3A%3A&limit=1000', options);
    if (!list.ok) throw new Error('banks');
    banks = (await list.json()).banks.map(item => item.bank_id)
      .filter(id => /^jianmu::(personal|project-[a-f0-9]{32})$/.test(id))
      .map(id => id.slice('jianmu::'.length));
  }
  const body = JSON.stringify({ query, budget: 'low', max_tokens: 1200, prefer_observations: true, include: { entities: null } });
  const search = async id => {
    const result = await fetch(`${url}/${encodeURIComponent('jianmu::' + id)}/memories/recall`, {
      ...options, method: 'POST', headers: { 'Content-Type': 'application/json' }, body,
    });
    if (result.status === 404) return [];
    if (!result.ok) throw new Error('recall');
    return (await result.json()).results.map(hit => ({
      bank: id, id: hit.id, text: hit.text, type: hit.type, documentId: hit.document_id,
    }));
  };
  const hits = [];
  for (let start = 0; start < banks.length && hits.length < 200; start += 4) {
    const batch = await Promise.allSettled(banks.slice(start, start + 4).map(search));
    if (!hits.length && batch.every(result => result.status === 'rejected')) throw new Error('recall');
    for (const result of batch) if (result.status === 'fulfilled') hits.push(...result.value);
    if (options.signal.aborted) break;
  }
  return hits;
}

async function curate({ bank, name, arguments: body }) {
  const url = server.getBaseUrl() + `/v1/default/banks/${encodeURIComponent('jianmu::' + bank)}/memories/${encodeURIComponent(name)}`;
  const response = await fetch(url, {
    method: 'PATCH', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), redirect: 'error', signal: AbortSignal.timeout(25000),
  });
  if (!response.ok) throw new Error('curate');
  return true;
}

async function dispatch(method, input) {
  if (method === 'start') return start(input);
  if (method === 'health') return await server.checkHealth() ? 'ready' : liveness(server);
  if (method === 'recall') return recall(input);
  if (method === 'curate') return curate(input);
  const core = workspace(input);
  switch (method) {
    case 'prompt':
      return memoryPrompt(core, input);
    case 'retain':
      await core.onTranscript(input.session, input.turns, input.complete);
      return true;
    case 'tools':
      return core.toolSpecs().map(spec => ({
        name: spec.name, description: spec.description, annotations: spec.annotations,
        inputSchema: toDshParameters(spec),
      }));
    case 'call': {
      const tool = core.toolSpecs().find(spec => spec.name === input.name);
      if (!tool) throw new Error('unknown tool');
      return tool.handler(input.arguments || {});
    }
    default: throw new Error('unknown method');
  }
}

const lines = createInterface({ input: process.stdin });
lines.on('line', async line => {
  const { id, method, params } = JSON.parse(line);
  try {
    const result = await dispatch(method, params[0]);
    process.stdout.write(JSON.stringify({ id, result, error: null }) + '\n');
  } catch {
    process.stdout.write(JSON.stringify({ id, result: null, error: method }) + '\n');
  }
});
lines.on('close', async () => {
  await Promise.all([...workspaces.values()].map(core => core.flush()));
  await server?.stop();
  if (process.platform === 'win32' && server && await liveness(server) === 'down') {
    try {
      execFileSync('uvx', ['--offline', '--from', 'hindsight-api@1.4.1', 'python', '-c',
        'import pg0, sys; pg0.stop(sys.argv[1])', instanceName], { windowsHide: true, timeout: 5000, stdio: 'ignore' });
    } catch {}
  }
  process.exit(0);
});
