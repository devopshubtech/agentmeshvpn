// Connect landing page for https://<server>/join.html#k=<key>&r=<rendezvous>.
// Phones: turns the link into an app deep link (agentmesh://join?...).
// Laptops: offers AgentMesh Connect for the visitor's computer and the command
// to run with this link. The key stays in the URL fragment, so it is never
// sent to the server in a page request.
(function () {
  var $ = function (id) { return document.getElementById(id); };
  var params = new URLSearchParams(location.hash.slice(1));
  var key = params.get('k');
  var rendezvous = params.get('r') || '';
  var link = location.href;
  if (!key) {
    $('error').hidden = false;
    document.querySelector('.tabs').hidden = true;
    return;
  }

  var ua = navigator.userAgent;
  var isAndroid = /Android/i.test(ua);
  var isIOS = /iPhone|iPad|iPod/i.test(ua) || (/Macintosh/.test(ua) && navigator.maxTouchPoints > 1);
  var os = /Windows/i.test(ua) ? 'windows' : /Macintosh|Mac OS X/i.test(ua) ? 'mac' : /Linux|X11|CrOS/i.test(ua) ? 'linux' : 'windows';

  // ---- tabs
  function show(tab) {
    $('laptop').hidden = tab !== 'laptop';
    $('phone').hidden = tab !== 'phone';
    $('tab-laptop').setAttribute('aria-selected', String(tab === 'laptop'));
    $('tab-phone').setAttribute('aria-selected', String(tab === 'phone'));
  }
  $('tab-laptop').addEventListener('click', function () { show('laptop'); });
  $('tab-phone').addEventListener('click', function () { show('phone'); });
  show(isAndroid || isIOS ? 'phone' : 'laptop');

  // ---- phone
  var q = new URLSearchParams({ u: location.origin, k: key });
  if (rendezvous) q.set('r', rendezvous);
  var apk = 'https://github.com/devopshubtech/AgentMesh/releases/latest/download/agentmesh-control.apk';
  // Chrome on Android: intent URL falls back to the APK download if the app is missing.
  $('open').href = isAndroid
    ? 'intent://join?' + q.toString() + '#Intent;scheme=agentmesh;package=io.agentmesh.control;S.browser_fallback_url=' +
      encodeURIComponent(apk) + ';end'
    : 'agentmesh://join?' + q.toString();
  $('code').value = link;

  // ---- laptop: one command that downloads AgentMesh Connect (from this
  // server when it hosts the files, else the latest release) and connects.
  var RELEASES = 'https://github.com/devopshubtech/AgentMesh/releases/latest/download/';
  var PKGS = [
    ['Windows (64-bit)', 'agentmesh-connect_windows_amd64.zip'],
    ['Windows (ARM)', 'agentmesh-connect_windows_arm64.zip'],
    ['Mac with Apple chip (M1–M4)', 'agentmesh-connect_darwin_arm64.tar.gz'],
    ['Mac with Intel chip', 'agentmesh-connect_darwin_amd64.tar.gz'],
    ['Linux (64-bit)', 'agentmesh-connect_linux_amd64.tar.gz'],
    ['Linux (ARM64)', 'agentmesh-connect_linux_arm64.tar.gz'],
  ];
  var quoted = '"' + link + '"';

  var SERVER = location.origin + '/downloads/';

  // The commands try GitHub first (fast everywhere), then this server a few
  // times, resuming a broken download, and only run the program once the
  // archive is complete. A slow or flaky server uplink then does not leave a
  // half-downloaded file behind.
  function commands() {
    var tries = function (f) {
      return [RELEASES + f, SERVER + f, SERVER + f, SERVER + f, SERVER + f, SERVER + f];
    };
    var unixFile = 'agentmesh-connect_$(uname -s | tr A-Z a-z)_$(uname -m | sed \'s/x86_64/amd64/;s/aarch64/arm64/\').tar.gz';
    var unixUrls = tries('$F').map(function (u) { return '"' + u + '"'; }).join(' ');
    var unix =
      'mkdir -p ~/agentmesh-connect && cd ~/agentmesh-connect && F=' + unixFile + ' && rm -f "$F" && ' +
      // Ubuntu and Debian desktops may have wget but not curl.
      'g() { if command -v curl >/dev/null; then curl -fsL --http1.1 --connect-timeout 20 -C - -o "$F" "$1"; else wget -q -c -T 20 -O "$F" "$1"; fi; } && ' +
      'echo "Downloading AgentMesh Connect..." && ' +
      'for u in ' + unixUrls + '; do tar -tzf "$F" >/dev/null 2>&1 && break; g "$u" 2>/dev/null || sleep 2; done; ' +
      'if tar -xzf "$F" 2>/dev/null; then sudo ./agentmesh-connect ' + quoted +
      '; else echo "Download failed. Check your internet connection and run the same command again."; fi';
    $('cmd-unix-mac').value = unix;
    $('cmd-unix-linux').value = unix;
    var winUrls = tries('$f').map(function (u) { return '"' + u + '"'; }).join(',');
    $('cmd-windows').value =
      '$d="$HOME\\agentmesh-connect"; New-Item -ItemType Directory -Force $d | Out-Null; cd $d; ' +
      '$a = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }; $f = "agentmesh-connect_windows_$a.zip"; ' +
      'Remove-Item -Force -ErrorAction SilentlyContinue $f, agentmesh-connect.exe; $ProgressPreference = "SilentlyContinue"; ' +
      'Write-Host "Downloading AgentMesh Connect..."; ' +
      'foreach ($u in ' + winUrls + ') { if (Test-Path agentmesh-connect.exe) { break }; ' +
      'curl.exe -fsL --http1.1 --connect-timeout 20 -C - -o $f $u 2>$null; try { Expand-Archive -Force $f . -ErrorAction Stop } catch { Start-Sleep 2 } }; ' +
      'if (Test-Path agentmesh-connect.exe) { Get-ChildItem | Unblock-File; .\\agentmesh-connect.exe ' + quoted +
      ' } else { Write-Host "Download failed. Check your internet connection and run the same command again." }';
    $('cmd-manual').value = 'sudo ./agentmesh-connect ' + quoted;
  }

  function renderDownloads(base) {
    var list = $('dl-list');
    list.textContent = '';
    PKGS.forEach(function (p) {
      var el = document.createElement('a');
      el.className = 'btn small';
      el.href = base + p[1];
      el.textContent = p[0];
      list.appendChild(el);
    });
  }
  commands();
  renderDownloads(RELEASES);
  fetch('/downloads/agentmesh-connect_windows_amd64.zip', { method: 'HEAD', cache: 'no-store' })
    .then(function (r) {
      if (r.ok && !/text\/html/.test(r.headers.get('content-type') || '')) renderDownloads(SERVER);
    })
    .catch(function () {});

  ['mac', 'windows', 'linux'].forEach(function (o) { $('run-' + o).hidden = o !== os; });
  $('show-all').addEventListener('click', function () {
    ['mac', 'windows', 'linux'].forEach(function (o) { $('run-' + o).hidden = false; });
    $('show-all').hidden = true;
  });

  // ---- copy buttons
  Array.prototype.forEach.call(document.querySelectorAll('[data-copy]'), function (b) {
    b.addEventListener('click', function () {
      var t = $(b.getAttribute('data-copy'));
      t.select();
      if (navigator.clipboard) navigator.clipboard.writeText(t.value);
      else document.execCommand('copy');
      var old = b.textContent;
      b.textContent = 'Copied';
      setTimeout(function () { b.textContent = old; }, 1500);
    });
  });
})();
