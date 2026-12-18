/* Affiliate click snippet. Needs ?via=<partner ref> (not ?ref=, which sites use for their own tracking) and consent (or data-consent="none").
   Writes first-party cookies: aff_ref=<ref>.<click_id> and aff_vid=<visitor id>.
   Attributes: data-product (required), data-consent="none", data-cookie-domain. */
(function () {
  var s = document.currentScript;
  if (!s) return;
  var loc = location;
  var domain = s.getAttribute('data-cookie-domain');
  var ref = new URLSearchParams(loc.search).get('via');
  // Same pattern as the service's refRE: nothing else may reach the cookie string.
  if (ref && !/^[a-z0-9][a-z0-9-]{2,31}$/.test(ref)) ref = null;
  var started = false;

  function read(name) {
    var m = document.cookie.match(new RegExp('(?:^|; )' + name + '=([^;]*)'));
    return m ? m[1] : null;
  }

  function write(name, value, days) {
    document.cookie = name + '=' + value + '; max-age=' + days * 86400 + '; path=/; SameSite=Lax' +
      (loc.protocol === 'https:' ? '; Secure' : '') + (domain ? '; domain=' + domain : '');
  }

  function track() {
    if (started || !ref) return;
    started = true;
    try {
      var origin = new URL(s.src).origin;
      var vid = read('aff_vid') || crypto.randomUUID();
      write('aff_vid', vid, 365);
      fetch(origin + '/v1/clicks', {
        method: 'POST',
        keepalive: true,
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          product: s.getAttribute('data-product'),
          ref: ref,
          visitor_id: vid,
          path: loc.pathname,
          referrer: document.referrer,
        }),
      })
        .then(function (r) {
          return r.ok ? r.json() : null;
        })
        .then(function (c) {
          if (c && /^[a-z2-7]{12}$/.test(c.click_id)) write('aff_ref', ref + '.' + c.click_id, c.cookie_days);
        })
        .catch(function () {});
    } catch (e) {}
  }

  window.affiliate = {
    consent: track,
    ref: function () {
      return read('aff_ref');
    },
  };
  if (s.getAttribute('data-consent') === 'none') track();
})();
