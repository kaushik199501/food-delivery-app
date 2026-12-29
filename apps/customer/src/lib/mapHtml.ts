import { config } from "./config";
import { fromWorld, toWorld } from "@fd/customer-core/mapMath";
import { colors } from "./theme";

/** The address map page: tiles, a fixed centre pin, drag to move, +/- to zoom. */
export function mapHtml(lat: number, lng: number): string {
  const tiles = JSON.stringify(config.mapTileUrl);
  const attribution = JSON.stringify(config.mapAttribution);
  return `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1,user-scalable=no">
<style>
html,body{margin:0;height:100%;overflow:hidden;background:#eef0f2;touch-action:none;font-family:sans-serif}
#m{position:absolute;inset:0}#m img{position:absolute;width:256px;height:256px;user-select:none;-webkit-user-drag:none}
#pin{position:absolute;left:50%;top:50%;width:34px;height:46px;margin:-46px 0 0 -17px;pointer-events:none}
#zoom{position:absolute;right:10px;top:10px;display:flex;flex-direction:column;gap:8px}
#zoom button{width:44px;height:44px;font-size:24px;border:0;border-radius:8px;background:#fff;box-shadow:0 1px 4px #0004}
#attr{position:absolute;left:4px;bottom:2px;font-size:10px;color:#333;background:#fffc;padding:1px 4px;border-radius:3px}
</style></head><body><div id="m"></div>
<svg id="pin" viewBox="0 0 34 46"><path d="M17 0C7.6 0 0 7.6 0 17c0 12.7 17 29 17 29s17-16.3 17-29C34 7.6 26.4 0 17 0z" fill="${colors.brand}"/><circle cx="17" cy="17" r="6.5" fill="#fff"/></svg>
<div id="zoom"><button id="zi" aria-label="Zoom in">+</button><button id="zo" aria-label="Zoom out">−</button></div>
<div id="attr"></div>
<script>
// Some bundlers wrap functions in __name(); harmless here.
var __name = function (f) { return f; };
${toWorld.toString()}
${fromWorld.toString()}
var TILES=${tiles}, z=17, c=toWorld(${Number(lat)},${Number(lng)},z), m=document.getElementById('m'), shown={};
document.getElementById('attr').textContent=${attribution};
function draw(){var w=innerWidth,h=innerHeight,x0=c.x-w/2,y0=c.y-h/2,want={},n=Math.pow(2,z);
 for(var tx=Math.floor(x0/256);tx<=Math.floor((x0+w)/256);tx++)for(var ty=Math.floor(y0/256);ty<=Math.floor((y0+h)/256);ty++){
  if(ty<0||ty>=n)continue;var k=z+'/'+tx+'/'+ty;want[k]=1;var img=shown[k];
  if(!img){img=document.createElement('img');img.src=TILES.replace('{z}',z).replace('{x}',((tx%n)+n)%n).replace('{y}',ty);m.appendChild(img);shown[k]=img;}
  img.style.left=(tx*256-x0)+'px';img.style.top=(ty*256-y0)+'px';}
 for(var k2 in shown)if(!want[k2]){m.removeChild(shown[k2]);delete shown[k2];}}
function report(){var p=fromWorld(c.x,c.y,z);window.ReactNativeWebView&&window.ReactNativeWebView.postMessage(JSON.stringify({lat:p.lat,lng:p.lng}));}
function zoom(d){var nz=Math.max(12,Math.min(19,z+d));if(nz===z)return;var p=fromWorld(c.x,c.y,z);z=nz;c=toWorld(p.lat,p.lng,z);draw();}
window.moveTo=function(a,b){c=toWorld(a,b,z);draw();report();};
var drag=null;
m.addEventListener('pointerdown',function(e){drag={x:e.clientX,y:e.clientY};m.setPointerCapture(e.pointerId);});
m.addEventListener('pointermove',function(e){if(!drag)return;c.x-=e.clientX-drag.x;c.y-=e.clientY-drag.y;drag={x:e.clientX,y:e.clientY};draw();});
function end(){if(drag){drag=null;report();}}
m.addEventListener('pointerup',end);m.addEventListener('pointercancel',end);
document.getElementById('zi').onclick=function(){zoom(1)};document.getElementById('zo').onclick=function(){zoom(-1)};
addEventListener('resize',draw);draw();
</script></body></html>`;
}

