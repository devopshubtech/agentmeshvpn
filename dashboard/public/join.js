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

  function render(base) {
    // macOS and Linux: pick the build with uname, unpack into ~/agentmesh-connect.
    var unix =
      'mkdir -p ~/agentmesh-connect && cd ~/agentmesh-connect && curl -fsSL "' + base +
      'agentmesh-connect_$(uname -s | tr A-Z a-z)_$(uname -m | sed \'s/x86_64/amd64/;s/aarch64/arm64/\').tar.gz" | tar -xz && sudo ./agentmesh-connect ' +
      quoted;
    $('cmd-unix-mac').value = unix;
    $('cmd-unix-linux').value = unix;
    $('cmd-windows').value =
      '$d="$HOME\\agentmesh-connect"; New-Item -ItemType Directory -Force $d | Out-Null; cd $d; ' +
      '$a = if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }; ' +
      '$ProgressPreference = "SilentlyContinue"; Invoke-WebRequest -UseBasicParsing "' + base +
      'agentmesh-connect_windows_$a.zip" -OutFile ac.zip; Expand-Archive -Force ac.zip .; .\\agentmesh-connect.exe ' + quoted;
    $('cmd-manual').value = 'sudo ./agentmesh-connect ' + quoted;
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
  render(RELEASES);
  fetch('/downloads/agentmesh-connect_windows_amd64.zip', { method: 'HEAD', cache: 'no-store' })
    .then(function (r) {
      if (r.ok && !/text\/html/.test(r.headers.get('content-type') || '')) render(location.origin + '/downloads/');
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
