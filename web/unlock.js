// The Unlock tab. Turns Commodore's install, open, and web blocks off and on
// over root, and shows the phone's Sailfish version so you can tell whether
// this firmware still allows it. Talks to the /api/lib/* routes in liberate.go.
(function(){
const items=[
 {k:"install",name:"Install any app",note:"Replaces the verified auditor so the phone stops refusing app installs. This is the one Commodore re-blocked - if it won't stick, the firmware is protecting it."},
 {k:"open",name:"Open any app",note:"Replaces the desktop launch auditor so a blocked app actually opens."},
 {k:"web",name:"Reach any website",note:"Empties the built-in domain blocklist (DNS level)."},
];
let st={},linked=false,busy=false;
function note(t,c){const e=$("libmsg");e.textContent=t||"";e.style.color=c=="bad"?"#ff8a80":c=="good"?"#7ee2a0":c=="warn"?"#ffce73":"#aeb4c2"}
function ver(){const e=$("libver");if(!linked||!st.osid){e.textContent="Connect to your phone to see its Sailfish version.";e.style.color="#aeb4c2";return}
 e.textContent="Sailfish OS "+(st.os||st.osid)+(st.patched?" - this version is at or past the build known to re-block this, so some switches may not hold.":".");e.style.color=st.patched?"#ffce73":"#aeb4c2"}
function render(){ver();
 const top=["lib_all","lib_reset","lib_reboot"];top.forEach(i=>$(i).disabled=!linked||busy);
 const box=$("libitems");box.innerHTML="";
 for(const it of items){const s=st[it.k]||"off",row=document.createElement("section");
  const label=s=="na"?"Not on this firmware":s=="on"?"Turn off":"Turn on";
  const state=s=="na"?"not present":s=="on"?"ON":"off";
  row.innerHTML='<div class="btns" style="align-items:center"><button></button><b style="min-width:150px">'+it.name+'</b><span class="note" style="margin:0"></span></div><p class="note">'+it.note+'</p>';
  const b=row.querySelector("button");b.textContent=label;b.disabled=!linked||busy||s=="na";
  b.classList.toggle("on",s=="on");
  row.querySelector("span").textContent=state;
  b.onclick=()=>act(it.k+"-"+(s=="on"?"off":"on"));
  box.append(row)}}
async function act(path,body){if(busy)return;busy=true;note("Working...");render();
 try{st=await post("lib/"+path,body||{});note(path.endsWith("-reboot")?"":"Done.","good")}
 catch(e){note(e instanceof TypeError?"Callback Command Center has closed. Start it again.":e.message,"bad");try{st=await post("lib/status",{})}catch{}}
 busy=false;render()}
async function refresh(){busy=true;render();try{st=await post("lib/status",{});note("")}catch(e){note(e.message,"bad")}busy=false;render()}
$("lib_all").onclick=()=>act("all-on");
$("lib_reset").onclick=()=>{if(confirm("Put the originals back for everything this tab changed?"))act("all-off")};
$("lib_reboot").onclick=async()=>{if(!confirm("Reboot the phone now? The connection will drop and the phone will take a minute to come back."))return;
 busy=true;note("Rebooting the phone...");render();try{await post("lib/reboot",{});note("Reboot sent. The phone will be back in a minute; reconnect then.","good")}catch(e){note(e.message,"bad")}busy=false;render()};
window.unlockTab={connected(on){linked=on;if(on)refresh();else{st={};render()}},shown(){if(linked&&!st.osid)refresh();else render()}};
render();
})();
