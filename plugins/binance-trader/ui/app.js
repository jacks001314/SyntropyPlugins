const pending = new Map()
let sequence = 0
function call(method, params = {}) { const id = `ui-${++sequence}`; parent.postMessage({type:'syntropy.plugin.call', id, method, params}, '*'); return new Promise((resolve,reject)=>pending.set(id,{resolve,reject})) }
function show(value) { document.querySelector('#output').textContent = JSON.stringify(value, null, 2) }
function params(form) {
  if (form === 'ticker') return {symbol:document.querySelector('#ticker-symbol').value}
  if (form === 'backtest') return {symbol:document.querySelector('#backtest-symbol').value,prices:document.querySelector('#prices').value.split(',').map(Number)}
  if (form === 'order') return {idempotencyKey:document.querySelector('#order-key').value,symbol:document.querySelector('#order-symbol').value,side:document.querySelector('#side').value,notionalUsd:Number(document.querySelector('#notional').value)}
  if (form === 'kill') return {reason:document.querySelector('#kill-reason').value}
  if (form === 'reset') return {operatorConfirmed:true}
  return {}
}
async function status() { const value=await call('binance.status'); document.querySelector('#environment').textContent=value.environment||'Unavailable'; const trading=document.querySelector('#trading'); trading.textContent=value.tradingEnabled?'Enabled':'Disabled'; trading.className=`metric ${value.tradingEnabled?'safe':'warn'}`; document.querySelector('#schema').textContent=String(value.databaseSchema??'—'); show(value) }
addEventListener('message',event=>{ if(event.source!==parent||event.data?.type!=='syntropy.plugin.result')return; const request=pending.get(event.data.id); if(!request)return; pending.delete(event.data.id); event.data.ok?request.resolve(event.data.value):request.reject(new Error(event.data.error||'Plugin call failed')) })
for(const button of document.querySelectorAll('button[data-method]')) button.addEventListener('click',async()=>{button.disabled=true;try{show(await call(button.dataset.method,params(button.dataset.form)))}catch(error){show({error:error.message})}finally{button.disabled=false}})
parent.postMessage({type:'syntropy.plugin.ready',view:'workbench',protocolVersion:1},'*')
status().catch(error=>show({error:error.message}))
