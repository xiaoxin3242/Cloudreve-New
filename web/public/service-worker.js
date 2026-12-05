// One-shot cleanup worker. When static asset acceleration is on, the app
// registers this instead of the functional sw.js so no service worker ever
// intercepts a page's requests. It removes the legacy Workbox caches before
// unregistering, then reloads clients once so subsequent asset requests really
// go to the acceleration domains.
self.addEventListener("install", function (e) {
  self.skipWaiting();
});

self.addEventListener("activate", function (e) {
  e.waitUntil(
    caches
      .keys()
      .then(function (keys) {
        return Promise.all(
          keys.map(function (key) {
            return caches.delete(key);
          }),
        );
      })
      .then(function () {
        return self.registration.unregister();
      })
      .then(function () {
        return self.clients.matchAll({ type: "window" });
      })
      .then(function (clients) {
        clients.forEach(function (client) {
          client.navigate(client.url);
        });
      }),
  );
});
