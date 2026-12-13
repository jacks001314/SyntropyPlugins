export function agentRequestText(request, attachmentCount = 0) {
  const attachmentLine = attachmentCount
    ? `本条消息同时携带 ${attachmentCount} 个附件，请把它与请求中的资料一起使用。`
    : ''
  return [
    `请处理我刚提交的学习请求（requestId: ${request.id}）。`,
    '先调用 teacher.request_list {"status":"pending"} 读取完整目标、模式、联网选项和附件资料。',
    '处理中请用 teacher.request_update 标记 in_progress，完成课程或课堂写入后标记 completed。',
    attachmentLine,
  ].filter(Boolean).join('\n')
}

export async function deliverAgentRequest({ agent, request, files = [], onDelivered }) {
  if (!agent?.sendMessage) throw new Error('当前客户端不支持直接派发 Agent，请升级 Syntropy')
  const result = await agent.sendMessage(agentRequestText(request, files.length), {
    requestId: request.id,
    ...(files.length ? { files } : {}),
  })
  onDelivered?.(result)
  return result
}
