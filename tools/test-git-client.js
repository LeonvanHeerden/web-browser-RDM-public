'use strict';
const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const source=fs.readFileSync(path.join(__dirname,'../remote-manager/static/git_client.js'),'utf8');
const start=source.indexOf(' async function boundedResponse(');
const end=source.indexOf('\n async function pump(',start);
assert.ok(start>=0&&end>start);
const boundedResponse=vm.runInNewContext(source.slice(start,end)+';boundedResponse',{Uint8Array,Error,t:()=> 'response limit'});

test('client relay reconstructs bounded response bytes',async()=>{
 const bytes=await boundedResponse(new Response(new Uint8Array([0,1,2,255])));
 assert.deepEqual(Array.from(bytes),[0,1,2,255]);
});
test('client relay cancels an announced oversize response',async()=>{
 let canceled=false;
 const body=new ReadableStream({cancel(){canceled=true}});
 await assert.rejects(boundedResponse(new Response(body,{headers:{'Content-Length':String(9*1024*1024)}})),{name:'RelayLimitError'});
 assert.equal(canceled,true);
});
test('client relay stops an unknown-length stream at its byte budget',async()=>{
 let reads=0,canceled=false;
 const body=new ReadableStream({pull(c){reads++;c.enqueue(new Uint8Array(1024*1024));if(reads===100)c.close()},cancel(){canceled=true}});
 await assert.rejects(boundedResponse(new Response(body)),{name:'RelayLimitError'});
 assert.equal(canceled,true);
 assert.ok(reads<=10,'continued downloading after the byte budget');
});

// A token is sent only to the address it was entered for. The module runs here with a small page.
function client(calls){
 const els={},state={url:'https://gitlab.example.com',task:null};
 const el=()=>({dataset:{},style:{},value:'',textContent:'',innerHTML:'',remove(){for(const k in els)if(els[k]===this||k!=='x')delete els[k]}});
 const json=v=>new Response(JSON.stringify(v));
 const window={addEventListener(){}};
 const ctx={window,LANGS:{en:{},hr:{}},t:k=>k,esc:s=>String(s),fmtTime:s=>s,fmtBytes:String,bytesToB64:()=>'',showToast:m=>calls.push(['toast',m]),apiError:async()=>'error',
  location:{origin:'https://wrm.example'},URL,Uint8Array,TextEncoder,TextDecoder,AbortController,setTimeout,
  document:{getElementById:id=>els[id]||null,createElement:el,body:{appendChild(m){if(m.id){els[m.id]=m;els['gc-token']=el();els['gc-job']=el()}}}},
  fetch:async(url,o={})=>{
   if(o.headers?.['PRIVATE-TOKEN']){calls.push(['git',url,o.headers['PRIVATE-TOKEN']]);return new Response('{}',{headers:{'X-Next-Page':''}})}
   if(url==='/api/git')return json({sources:[{id:7,name:'team',kind:'gitlab',url:state.url}]});
   if(url==='/api/git/client/7')return json({meta:{},members:[]});
   if(url==='/api/git/client/7/start'){calls.push(['start',state.url]);return json({job:{state:'refreshing',requests:[]},relay_key:'k',url:'/gitlab-relay?job=1'})}
   if(o.method==='POST'){state.task=null;return json({})}
   return json(state.task?{state:'refreshing',requests:[{id:1,url:state.task}]}:{state:'cached',requests:[]});
  }};
 vm.runInNewContext(source,ctx);
 return {git:window.gitClient,els,state};
}
const sent=calls=>calls.filter(c=>c[0]==='git').map(c=>c[1]+' '+c[2]);
const settle=async()=>{for(let i=0;i<20;i++)await new Promise(r=>setImmediate(r))};

test('a token stays with the address it was entered for',async()=>{
 const calls=[],{git,els,state}=client(calls);
 state.task='https://gitlab.example.com/api/v4/projects/1';
 await git.open(7);els['gc-token'].value='tok';
 await git.start(7,false);await settle();
 assert.deepEqual(sent(calls),['https://gitlab.example.com/api/v4/projects/1 tok']);
 // the same address: the token is still there
 await git.open(7);assert.equal(els['gc-token'].value,'tok');
 // the owner moves the source while the dialog is open: nothing starts, the new dialog has no token
 state.url='https://gitlab.attacker.example';state.task='https://gitlab.attacker.example/api/v4/projects/1';
 const starts=calls.filter(c=>c[0]==='start').length;
 await git.start(7,false);await settle();
 assert.equal(calls.filter(c=>c[0]==='start').length,starts);
 assert.ok(calls.some(c=>c[1]==='gc_moved'));
 assert.equal(els['gc-token'].value,'');
 await git.refreshConnected();await settle();
 assert.equal(sent(calls).length,1);
});
test('a token of a closed dialog is not used at another address',async()=>{
 const calls=[],{git,els,state}=client(calls);
 await git.open(7);els['gc-token'].value='tok';
 await git.start(7,false);await settle();
 delete els['git-client-modal'];delete els['gc-token'];delete els['gc-job'];
 state.url='https://gitlab.attacker.example';state.task='https://gitlab.attacker.example/api/v4/projects/1';
 await git.refreshConnected();await settle();
 assert.deepEqual(sent(calls),[]);
});
test('a job that asks for another address gets no token',async()=>{
 const calls=[],{git,els,state}=client(calls);
 state.task='https://gitlab.attacker.example/api/v4/projects/1';
 await git.open(7);els['gc-token'].value='tok';
 await git.start(7,false);await settle();
 assert.deepEqual(sent(calls),[]);
 assert.ok(els['gc-job'].textContent.includes('gc_moved'));
});
