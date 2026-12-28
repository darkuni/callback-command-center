// The Terminal tab: a shell on the phone.
(()=>{
let term,fit,id="",ctl=null,isRoot=false,queue=Promise.resolve(),pend="",want=null;
const send=(path,body)=>fetch("api/term/"+path,{method:"POST",headers:{"X-Token":token},body:JSON.stringify(body)});
const say=t=>$("termnote").textContent=t;
// Keys are sent one request at a time so that they arrive in order.
function type(d){if(!id)return;pend+=d;const me=id;queue=queue.then(async()=>{if(!pend||me!=id)return;const x=pend;pend="";try{await send("type",{id:me,data:x})}catch{}})}
function build(){if(term)return;
 term=new Terminal({fontFamily:"ui-monospace,Menlo,Consolas,'DejaVu Sans Mono',monospace",fontSize:14,scrollback:8000,cursorBlink:true,theme:{background:"#0f1115",foreground:"#e7e8ec",cursor:"#7db2ff",selectionBackground:"#36588a"}});
 fit=new FitAddon.FitAddon;term.loadAddon(fit);term.open($("term"));fit.fit();
 term.onData(type);term.onResize(({cols,rows})=>id&&send("size",{id,cols,rows}).catch(()=>{}));
 // Ctrl+C copies when text is selected and interrupts when none is.
 term.attachCustomKeyEventHandler(e=>{const k=e.key.toLowerCase();if(e.type!="keydown"||!(e.ctrlKey||e.metaKey))return true;
  if(k=="c"&&(term.hasSelection()||e.shiftKey)){e.preventDefault();if(term.hasSelection()){navigator.clipboard.writeText(term.getSelection());term.clearSelection()}return false}
  return k!="v"});
 new ResizeObserver(()=>{if(!$("p_term").hidden)fit.fit()}).observe($("term"))}
async function start(root,path){if(!linked)return;stop();build();term.reset();fit.fit();isRoot=root;const c=ctl=new AbortController;show();say("Opening...");
 try{const r=await fetch("api/term/open",{method:"POST",headers:{"X-Token":token},signal:c.signal,body:JSON.stringify({root,path:path||"",cols:term.cols,rows:term.rows})});
  if(!r.ok)throw Error((await r.json()).error);
  if(ctl!=c)return;id=r.headers.get("X-Term");pend="";show();say(root?"Root shell. Everything you type here runs with full control of the phone.":"");term.focus();
  const rd=r.body.getReader();for(;;){const{done,value}=await rd.read();if(done||ctl!=c)break;await new Promise(y=>term.write(value,y))}
  if(ctl==c){ended();say("The shell has ended. Open a new one to go on.")}}
 catch(e){if(ctl==c){ended();say(e instanceof TypeError?"The connection was lost.":e.message)}}}
function ended(){id="";ctl=null;show()}
function stop(){if(ctl){const c=ctl;ctl=null;id="";c.abort()}}
function show(){$("tuser").disabled=$("troot").disabled=!linked;$("tclose").disabled=!ctl;$("p_term").classList.toggle("root",!!ctl&&isRoot);if(!linked)say("Connect to the phone above to open a shell.")}
$("tuser").onclick=()=>start(false);$("troot").onclick=()=>start(true);$("tclose").onclick=()=>{stop();show();say("Closed.")};
// Ctrl+W closes a browser tab, and people press it in shells.
addEventListener("beforeunload",e=>{if(id)e.preventDefault()});
window.termTab={
 shown(){document.body.classList.add("wide");if(want){const w=want;want=null;start(w.root,w.path)}else if(linked&&!ctl&&!term)start(false);else{term&&(fit.fit(),term.focus());show()}},
 connected(){stop();show();if(linked){say("");if(!$("p_term").hidden)start(false)}},stop,
 at(root,path){want={root,path};$("tabs").querySelector("[data-t=term]").click()}};
show()})();
