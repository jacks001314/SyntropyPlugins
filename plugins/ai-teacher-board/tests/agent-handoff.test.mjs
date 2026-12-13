import assert from 'node:assert/strict'
import test from 'node:test'

import { agentRequestText, deliverAgentRequest } from '../ui/agent-handoff.js'

test('agentRequestText identifies the queued request and attachment count', () => {
  const text = agentRequestText({ id: 'req-123' }, 2)
  assert.match(text, /requestId: req-123/u)
  assert.match(text, /teacher\.request_list/u)
  assert.match(text, /teacher\.request_update/u)
  assert.match(text, /2 个附件/u)
})

test('deliverAgentRequest forwards files and keeps the request identity stable', async () => {
  const calls = []
  const file = new File(['notes'], 'notes.txt', { type: 'text/plain' })
  const agent = {
    async sendMessage(text, options) {
      calls.push({ text, options })
      return { messageId: `message-${calls.length}` }
    },
  }
  const delivered = []
  const first = await deliverAgentRequest({
    agent,
    files: [file],
    onDelivered: (result) => delivered.push(result),
    request: { id: 'req-123' },
  })
  await deliverAgentRequest({ agent, files: [file], request: { id: 'req-123' } })

  assert.equal(first.messageId, 'message-1')
  assert.deepEqual(delivered, [{ messageId: 'message-1' }])
  assert.equal(calls.length, 2)
  assert.equal(calls[0].options.requestId, 'req-123')
  assert.equal(calls[1].options.requestId, 'req-123')
  assert.deepEqual(calls[0].options.files, [file])
  assert.match(calls[0].text, /requestId: req-123/u)
})

test('deliverAgentRequest fails clearly on an older host', async () => {
  await assert.rejects(
    deliverAgentRequest({ agent: null, request: { id: 'req-123' } }),
    /当前客户端不支持直接派发 Agent/u,
  )
})
