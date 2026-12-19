/* Munimji phone -> PC over the internet, through his own Google Drive.
 *
 * The phone page served by the PC cannot do this: a page on http://192.168.x.x
 * has no Google sign-in and no offline app. So the same page also lives on
 * GitHub Pages (https), where Google will talk to it. This file is that part.
 *
 * What it does: takes the already sealed entry (the key never leaves the phone
 * and the PC), makes a folder called "Munshiji inbox" in his Drive if it is not
 * there, and puts the sealed file in it. Drive for Desktop brings the folder
 * down to the PC; the PC opens it with the same key. Google only ever holds a
 * locked file, and the app can only touch files it made itself.
 */
(function (root) {
  "use strict";

  /* drive.file: jo file app ne khud banayi (phone ki entries).
     drive.readonly: PC ki rakhi hui snapshot padhne ke liye - wo file app ne
     nahi banayi, isliye drive.file usse dekh hi nahi sakta. */
  var SCOPE = "https://www.googleapis.com/auth/drive.file https://www.googleapis.com/auth/drive.readonly";
  var SNAP_NAME = "hisab-phone.enc.json";
  var FOLDER_NAME = "Munshiji inbox";
  var LS_CLIENT = "munshi_drive_client";
  var LS_FOLDER = "munshi_drive_folder";
  var LS_TOKEN = "munshi_drive_token";

  var st = { clientId: "", token: "", exp: 0, folderId: "", msg: "not connected", lastErr: "" };

  function ls(k, v) {
    try {
      if (v === undefined) return root.localStorage.getItem(k) || "";
      if (v === null) root.localStorage.removeItem(k);
      else root.localStorage.setItem(k, String(v));
    } catch (e) {}
    return "";
  }

  function boot() {
    st.clientId = ls(LS_CLIENT);
    st.folderId = ls(LS_FOLDER);
    var t = ls(LS_TOKEN);
    if (t) {
      try { var j = JSON.parse(t); if (j.exp > Date.now() + 60000) { st.token = j.tok; st.exp = j.exp; st.msg = "connected"; } } catch (e) {}
    }
  }
  boot();

  function setClientId(id) { st.clientId = String(id || "").trim(); ls(LS_CLIENT, st.clientId); }
  function clientId() { return st.clientId; }
  function connected() { return !!st.token && st.exp > Date.now() + 30000; }
  function status() { return { connected: connected(), clientId: st.clientId, folderId: st.folderId, msg: st.msg, error: st.lastErr }; }

  function saveToken(tok, expiresIn) {
    st.token = tok;
    st.exp = Date.now() + (Number(expiresIn || 3500) * 1000);
    ls(LS_TOKEN, JSON.stringify({ tok: tok, exp: st.exp }));
  }

  /* Sign in. Must be called from a click: Google refuses a popup nobody asked for. */
  function connect() {
    return new Promise(function (resolve, reject) {
      if (!st.clientId) { st.msg = "no client id yet"; return reject(new Error("Paste the client ID from your Google Cloud project first.")); }
      if (!root.google || !root.google.accounts || !root.google.accounts.oauth2) {
        st.msg = "google not loaded";
        return reject(new Error("Google's sign-in script did not load. Check the phone's internet and try again."));
      }
      var done = false;
      var tc = root.google.accounts.oauth2.initTokenClient({
        client_id: st.clientId,
        scope: SCOPE,
        callback: function (resp) {
          if (done) return;
          done = true;
          if (resp && resp.access_token) {
            saveToken(resp.access_token, resp.expires_in);
            st.msg = "connected";
            resolve(true);
          } else {
            st.msg = "not connected";
            st.lastErr = (resp && resp.error) || "no token";
            reject(new Error("Google did not give permission. " + st.lastErr));
          }
        }
      });
      st.msg = "asking google...";
      try { tc.requestAccessToken({ prompt: connected() ? "" : "consent" }); }
      catch (e) { done = true; reject(e); }
    });
  }

  async function api(path, opts) {
    opts = opts || {};
    opts.headers = Object.assign({ Authorization: "Bearer " + st.token }, opts.headers || {});
    var r = await fetch("https://www.googleapis.com" + path, opts);
    if (r.status === 401) { st.token = ""; ls(LS_TOKEN, null); throw new Error("Google sign-in has expired. Connect again."); }
    var j = null;
    try { j = await r.json(); } catch (e) {}
    if (!r.ok) throw new Error((j && j.error && j.error.message) || ("Drive answered " + r.status));
    return j;
  }

  /* The folder the app made. Created once, remembered. */
  async function ensureFolder() {
    if (st.folderId) return st.folderId;
    var q = encodeURIComponent("name='" + FOLDER_NAME + "' and mimeType='application/vnd.google-apps.folder' and trashed=false");
    var found = await api("/drive/v3/files?q=" + q + "&fields=files(id,name)&spaces=drive");
    if (found && found.files && found.files.length) {
      st.folderId = found.files[0].id;
    } else {
      var made = await api("/drive/v3/files?fields=id", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name: FOLDER_NAME, mimeType: "application/vnd.google-apps.folder" })
      });
      st.folderId = made.id;
    }
    ls(LS_FOLDER, st.folderId);
    return st.folderId;
  }

  /* Put one sealed entry in the folder. Name is the entry id, so the same
     entry twice is the same file, not two entries. */
  async function upload(id, sealedText) {
    if (!connected()) throw new Error("Drive is not connected.");
    var folder = await ensureFolder();
    var boundary = "munshi" + Math.random().toString(36).slice(2);
    var meta = JSON.stringify({ name: id + ".json", parents: [folder], mimeType: "application/json" });
    var body =
      "--" + boundary + "\r\nContent-Type: application/json; charset=UTF-8\r\n\r\n" + meta + "\r\n" +
      "--" + boundary + "\r\nContent-Type: application/json\r\n\r\n" + sealedText + "\r\n" +
      "--" + boundary + "--";
    var r = await fetch("https://www.googleapis.com/upload/drive/v3/files?uploadType=multipart&fields=id,name", {
      method: "POST",
      headers: { Authorization: "Bearer " + st.token, "Content-Type": "multipart/related; boundary=" + boundary },
      body: body
    });
    var j = null;
    try { j = await r.json(); } catch (e) {}
    if (!r.ok) {
      // 409 = this exact file name already exists in the folder: the entry is
      // already there, which is a success for our purpose, not a failure.
      if (r.status === 409) return { id: id, name: id + ".json", already: true };
      throw new Error((j && j.error && j.error.message) || ("Drive answered " + r.status));
    }
    return j;
  }

  /* The locked books file the PC published. Found by name, newest first. */
  async function findSnapshot() {
    if (!connected()) throw new Error("Google is not connected yet.");
    var q = encodeURIComponent("name='" + SNAP_NAME + "' and trashed=false");
    var j = await api("/drive/v3/files?q=" + q + "&orderBy=modifiedTime desc&fields=files(id,name,modifiedTime,size)&spaces=drive");
    var files = (j && j.files) || [];
    if (!files.length) { var e = new Error("nofile"); e.code = "nofile"; throw e; }
    return files[0];
  }

  /* Read that file's text. Still locked - the password opens it on the phone. */
  async function readSnapshot() {
    var f = await findSnapshot();
    var r = await fetch("https://www.googleapis.com/drive/v3/files/" + f.id + "?alt=media", {
      headers: { Authorization: "Bearer " + st.token }
    });
    if (r.status === 401) { st.token = ""; ls(LS_TOKEN, null); throw new Error("Google sign-in has expired. Connect again."); }
    if (!r.ok) throw new Error("Drive answered " + r.status);
    return { text: await r.text(), name: f.name, modified: f.modifiedTime || "" };
  }

  root.MunshiDrive = {
    setClientId: setClientId, clientId: clientId, connect: connect,
    connected: connected, status: status, upload: upload, ensureFolder: ensureFolder,
    findSnapshot: findSnapshot, readSnapshot: readSnapshot,
    _state: st, _api: api
  };
})(typeof self !== "undefined" ? self : this);
