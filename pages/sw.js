var CACHE = "hisab-v17";
var FILES = ["./", "./index.html", "./data.js", "./manifest.webmanifest"];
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
  // Asli Tally ka data kabhi cache me nahi. Sirf app ke apne files.
  // data.enc bhi nahi: wahi locked books hain, aur hamesha taaza chahiye.
  if(e.request.url.indexOf("/api/") !== -1) return;
  if(e.request.url.indexOf("data.enc") !== -1) return;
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
