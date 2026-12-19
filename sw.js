/* Munimji phone - offline copy, network-first so a new build lands on reload. */
var CACHE = "munimji-1.184";
var FILES = ["./", "./index.html", "./data.js?v=1.184", "./drive.js?v=1.184",
             "./manifest.webmanifest?v=1.184", "./icon-192.png", "./icon-512.png"];
self.addEventListener("install", function(e){
  e.waitUntil(caches.open(CACHE).then(function(c){ return c.addAll(FILES); }).catch(function(){}));
  self.skipWaiting();
});
self.addEventListener("activate", function(e){
  e.waitUntil(caches.keys().then(function(keys){
    return Promise.all(keys.map(function(k){ if(k!==CACHE) return caches.delete(k); }));
  }));
  self.clients.claim();
});
self.addEventListener("fetch", function(e){
  if(e.request.method !== "GET") return;
  var u = e.request.url;
  if(u.indexOf("/api/") !== -1) return;
  if(u.indexOf("googleapis.com") !== -1) return;
  if(u.indexOf("gstatic.com") !== -1) return;
  if(u.indexOf("data.enc") !== -1) return;
  e.respondWith(
    fetch(e.request).then(function(resp){
      var copy = resp.clone();
      caches.open(CACHE).then(function(c){ c.put(e.request, copy); }).catch(function(){});
      return resp;
    }).catch(function(){
      return caches.match(e.request).then(function(r){ return r || caches.match("./index.html"); });
    })
  );
});
