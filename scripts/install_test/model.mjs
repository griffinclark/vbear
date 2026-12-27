// Answers like the Anthropic and OpenAI model services, and saves each request
// on one line: the path, then the body.
import { appendFileSync } from 'node:fs';
import { createServer } from 'node:http';

const text = 'This is a stand-in for a model.';
const events = {
  '/v1/messages': [
    ['message_start', { message: { id: 'msg_1', type: 'message', role: 'assistant', model: 'test', content: [], stop_reason: null, stop_sequence: null, usage: { input_tokens: 1, output_tokens: 1 } } }],
    ['content_block_start', { index: 0, content_block: { type: 'text', text: '' } }],
    ['content_block_delta', { index: 0, delta: { type: 'text_delta', text } }],
    ['content_block_stop', { index: 0 }],
    ['message_delta', { delta: { stop_reason: 'end_turn', stop_sequence: null }, usage: { output_tokens: 1 } }],
    ['message_stop', {}],
  ],
  '/v1/responses': [
    ['response.created', { response: { id: 'resp_1' } }],
    ['response.output_item.done', { output_index: 0, item: { type: 'message', role: 'assistant', id: 'msg_1', content: [{ type: 'output_text', text }] } }],
    ['response.completed', { response: { id: 'resp_1', usage: { input_tokens: 1, input_tokens_details: null, output_tokens: 1, output_tokens_details: null, total_tokens: 2 } } }],
  ],
};

createServer(async (request, response) => {
  let body = '';
  for await (const chunk of request) body += chunk;
  const path = new URL(request.url, 'http://localhost').pathname;
  appendFileSync(process.argv[2], `${path} ${body}\n`);
  if (!events[path]) return response.writeHead(404, { 'content-type': 'application/json' }).end('{}');
  response.writeHead(200, { 'content-type': 'text/event-stream' });
  for (const [type, data] of events[path]) response.write(`event: ${type}\ndata: ${JSON.stringify({ type, ...data })}\n\n`);
  response.end();
}).listen(8199, '127.0.0.1', () => console.log('ready'));
