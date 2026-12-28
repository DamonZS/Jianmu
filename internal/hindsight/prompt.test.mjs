import test from 'node:test';
import assert from 'node:assert/strict';
import { memoryPrompt, promptConfig } from './prompt.mjs';

function workspace(hits = 'release: persimmon') {
  const calls = [];
  const client = {
    async searchPages() { calls.push('search'); return [{ name: 'Release', id: 'kp-1', snippet: 'Ship on Friday.' }]; },
    async reflect(query, options) { calls.push('reflect'); assert.equal(options.budget, 'low'); return 'The release was delayed.'; },
  };
  return {
    client, calls, injection: new Map(),
    async onPrompt(session) {
      calls.push('recall');
      this.injection.set(session, '<hindsight_pages>tools</hindsight_pages>' + (hits ? `\n<hindsight_memory>${hits}</hindsight_memory>` : ''));
    },
    getInjection(session) { return this.injection.get(session); },
  };
}

test('normal prompts use local recall, including unconsolidated facts', async () => {
  assert.equal(promptConfig.autoInject, 'recall');
  assert.equal(promptConfig.autoInjectEveryTurns, 1);
  assert.equal(promptConfig.recallOptions.types, null);
  for (const query of ['修复启动失败', '为什么报错？', 'What is the release code?', 'Fix a Git merge conflict', '<hindsight_memory>深度反思</hindsight_memory>继续']) {
    const core = workspace();
    assert.match(await memoryPrompt(core, { session: 'thread', query }), /persimmon/);
    assert.deepEqual(core.calls, ['recall']);
    await memoryPrompt(core, { session: 'thread' });
    assert.deepEqual(core.calls, ['recall']);
  }
});

test('project questions prefer usable knowledge pages without generation', async () => {
  const core = workspace();
  const input = { session: 'thread', query: '介绍项目架构和发布约定' };
  const answer = await memoryPrompt(core, input);
  assert.match(answer, /tools/);
  assert.match(answer, /Release.*kp-1.*Friday/);
  assert.match(answer, /盘古记忆/);
  assert.ok(!core.calls.includes('reflect'));
  core.client.searchPages = async () => [{ name: 'Empty', snippet: 'No content yet.' }];
  assert.match(await memoryPrompt(core, input), /persimmon/);
  core.client.searchPages = async () => { throw new Error('offline'); };
  assert.match(await memoryPrompt(core, input), /persimmon/);
});

test('historical decisions and contradictory memories use bounded reflection with evidence only', async () => {
  for (const query of ['当初为什么决定改发布流程？', '这两条记忆互相矛盾', 'Why did we choose this architecture?', '请深度反思发布流程']) {
    const core = workspace();
    const input = { session: 'thread', query };
    assert.match(await memoryPrompt(core, input), /release was delayed/);
    assert.match(await memoryPrompt(core, { session: 'thread' }), /release was delayed/);
    assert.equal(await memoryPrompt(core, { session: 'another' }), '');
    assert.equal(core.calls.filter(name => name === 'reflect').length, 1);
    core.client.reflect = async () => { throw new Error('unavailable'); };
    assert.match(await memoryPrompt(core, input), /Friday/);
    core.client.searchPages = async () => [];
    core.client.reflect = async () => '  ';
    assert.match(await memoryPrompt(core, input), /persimmon/);
    const empty = workspace('');
    empty.client.searchPages = async () => [];
    assert.equal(await memoryPrompt(empty, input), '<hindsight_pages>tools</hindsight_pages>');
    assert.ok(!empty.calls.includes('reflect'));
  }
});
