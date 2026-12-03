const fs=require('fs'),crypto=require('crypto');
const totp=require('/data/bin/totp.js');
const env={};for(const l of fs.readFileSync('/data/state/link/link.env','utf8').split('\n')){const m=l.match(/^([A-Z_]+)=(.*)$/);if(m)env[m[1]]=m[2].trim();}
const U='https://lang.xyz777.cc.cd/lx/v1/ping';
function hdr(o){const now=Math.floor(Date.now()/1000);const c=totp.current(env.LINK_SEC_B,now);return Object.assign({'content-type':'application/json','x-link-from':'x3','x-link-ts':String(now),'x-link-nonce':crypto.randomBytes(12).toString('hex'),'x-link-totp':c.code},o||{});}
(async()=>{
 const out=[];
 let r=await fetch(U,{method:'POST',headers:hdr(),body:'{}'}); out.push(['正确token',r.status]);
 const h=hdr();
 r=await fetch(U,{method:'POST',headers:h,body:'{}'}); const first=r.status;
 r=await fetch(U,{method:'POST',headers:h,body:'{}'}); out.push(['重放nonce',first+'->'+r.status]);
 r=await fetch(U,{method:'POST',headers:hdr({'x-link-totp':'12345'}),body:'{}'}); out.push(['错误token',r.status]);
 r=await fetch(U,{method:'POST',headers:hdr({'x-link-ts':String(Math.floor(Date.now()/1000)-400)}),body:'{}'}); out.push(['过期ts',r.status]);
 r=await fetch(U,{method:'POST',headers:hdr({'x-link-from':'x9'}),body:'{}'}); out.push(['错from',r.status]);
 r=await fetch(U,{method:'POST',headers:{'content-type':'application/json'},body:'{}'}); out.push(['无认证头',r.status]);
 console.log(JSON.stringify(out));
})();
