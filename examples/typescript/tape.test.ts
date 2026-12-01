// Replays examples/tapes through the OpenAI TypeScript SDK.
// Start the proxy first: tape serve --mode replay --tapes examples/tapes
import OpenAI from 'openai';
import { expect, test } from 'vitest';

const ANSWER = 'Tape records the stream once and replays every chunk exactly as it arrived.';
const TAPE_URL = process.env['TAPE_URL'] ?? 'http://127.0.0.1:8787';

test('streamed answer replays from tape', async () => {
  // Replay needs no real key: the proxy never forwards in replay mode.
  const client = new OpenAI({ baseURL: `${TAPE_URL}/v1`, apiKey: 'sk-replay-only', maxRetries: 0 });
  const stream = await client.chat.completions.create({
    model: 'example-model',
    messages: [{ role: 'user', content: 'What does Tape do?' }],
    stream: true,
  });
  const deltas: string[] = [];
  for await (const chunk of stream) {
    const choice = chunk.choices[0];
    if (choice) deltas.push(choice.delta.content ?? '');
  }
  expect(deltas.join('')).toBe(ANSWER);
  expect(deltas.length).toBe(ANSWER.split(' ').length + 2); // role chunk, one per word, stop chunk
});
