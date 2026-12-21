/* The behaviour layer. Vanilla ES5, no build step, no dependencies.
 *
 * It enhances markup Go already emitted and never renders content (R-2.11,
 * R-2.12). Every section, row and figure is in the document before this file
 * runs; turn JavaScript off and the report is longer, unsorted and complete.
 * Nothing below writes a cell, a row or a heading — it reorders, hides,
 * measures and exports what is already there.
 *
 * Ported from the reference mockup's script block, minus its render* family:
 * the mockup builds its tables from an embedded data block because it has no
 * Go behind it, and REQUIREMENTS.md § 2.4 states that is not the target
 * architecture.
 */

(function () {
  'use strict';

  /* ── constants ─────────────────────────────────────────────────────────
     The sort indicator is U+25B4 ▴ ascending and U+25BE ▾ descending, fixed
     by modules.md. numOf strips exactly those two characters, so the
     indicator and the parser are a matched pair (formatting.md § 7): swap in
     ↑↓ and every sort and every export on that column breaks silently. */
  var ASC_GLYPH = '▴';
  var DESC_GLYPH = '▾';
  var CSV_MIME = 'text/csv;charset=utf-8';
  var JSON_MIME = 'application/json';

  /* ── helpers ───────────────────────────────────────────────────────────── */

  function el(id) { return document.getElementById(id); }

  // NodeList.forEach is not universal; Array.prototype.forEach.call is.
  function each(list, fn) { Array.prototype.forEach.call(list, fn); }

  function txt(node) { return node ? node.textContent.replace(/\s+/g, ' ').trim() : ''; }

  function cnt(n) { return Number(n).toLocaleString('en-US'); }

  /* ── the parse-back contract (formatting.md § 7) ───────────────────────── */

  // Strips thousands separators, the currency symbol, the percent sign, the
  // two sort glyphs and a leading plus; converts U+2212 to ASCII; expands K, M
  // and B. A column it cannot parse sorts alphabetically and exports as text,
  // which is usually the visible symptom of a formatter it has not been told
  // about.
  //
  // The WHOLE string has to parse. formatting.md § 7 writes this as
  // parseFloat, which takes the longest numeric prefix and discards the rest,
  // and the prefix rule is wrong in both directions on real cells:
  //
  //   - "2026-05-23" parses as 2026, identical for every row in a Date
  //     column. Array.sort is stable, so the glyph and aria-sort flip and the
  //     rows never move — a sort control that cannot be seen to do nothing.
  //   - "01Amazon EC2", a ranked key, parses as 1 and sorts as a number while
  //     exporting as a name.
  //
  // Returning null for both puts them on § 7's own designed fallback —
  // localeCompare — and an ISO 8601 date sorts chronologically as a string, so
  // the column starts working rather than merely stopping lying. The spec's
  // requirements bind; its reference code does not (the same call already made
  // for Compact and applyCap).
  function numOf(s) {
    var t = String(s).replace(/[,$\s%▴▾]/g, '').replace(/^\+/, '').replace(/−/g, '-');
    var m = /^(-?(?:\d+\.?\d*|\.\d+))(?:([KMB])|([eE][+-]?\d+))?$/.exec(t);
    if (!m) return null;
    var exponent = m[2] === 'K' ? 'e3' : m[2] === 'M' ? 'e6' : m[2] === 'B' ? 'e9' : m[3] || '';
    var n = Number(m[1] + exponent);
    return isFinite(n) ? n : null;
  }

  /* ── export value rules ────────────────────────────────────────────────── */

  // R-7.10: quote a value containing a comma, a double quote, CR or LF, and
  // double the embedded quotes. A parsing concern, and only that.
  function csvCell(v) {
    return /[",\r\n]/.test(v) ? '"' + v.replace(/"/g, '""') + '"' : v;
  }

  // R-7.14: a cell whose first character is = + - @ TAB or CR is a formula to
  // a spreadsheet, and =HYPERLINK(...) or a +cmd|... DDE payload executes on
  // open. Account names, owners and recommendation text are strings this
  // report does not control.
  //
  // It runs after the numeric conversion, so a genuine negative number has
  // already become one and must not be mangled. The number carve-out below
  // makes that true of the function itself and not only of its call site: the
  // value it skips is exactly what String(numOf(...)) produces.
  //
  // The two are not the same test, and the asymmetry is deliberate rather
  // than overlooked. formatting.md § 7 note 3 keys the exemption on a cell
  // *having been converted*; this keys it on a cell *looking* numeric, which
  // is all a string[][] call site can see. The gap either way is a string
  // that looks like a bare number but stayed text — harmless to leave
  // unprefixed, since a spreadsheet reading it as a number is what the
  // conversion would have produced anyway.
  function guard(v) {
    if (!/^[=+\-@\t\r]/.test(v)) return v;
    if (/^[-+]?(?:\d+\.?\d*|\.\d+)(?:[eE][-+]?\d+)?$/.test(v)) return v;
    return "'" + v;
  }

  // The text half of cellValue: whitespace collapse, the placeholder-dash
  // rule and the numeric conversion (R-7.7). Separated from the DOM half so
  // the value rules can be tested without a document.
  function cellText(v, numeric) {
    v = v.replace(/\s+/g, ' ').trim();
    if (numeric) {
      if (/^[—–−-]$/.test(v)) return ''; // a placeholder dash is no value
      var n = numOf(v);
      if (n !== null) return String(n);
    }
    return v.replace(/−/g, '-');
  }

  // One cell, one value. Sparklines and bars carry no text, share bars keep
  // theirs in <em>, and .d is an editorial gloss on the key column, not data
  // (R-7.8).
  function cellValue(td, numeric) {
    var v;
    if (td.hasAttribute('data-x')) v = td.getAttribute('data-x');
    else {
      var em = td.querySelector('.sb em');
      if (em) v = em.textContent;
      else {
        var c = td.cloneNode(true);
        each(c.querySelectorAll('svg, .d, .rank, .twist, button'), function (x) {
          if (x.parentNode) x.parentNode.removeChild(x);
        });
        v = c.textContent;
      }
    }
    return cellText(v, !!numeric && td.classList.contains('n'));
  }

  // Keep the declared grid independent of the span used for browser layout.
  var declaredRowSpans = new WeakMap();

  function declaredRowSpan(cell) {
    return declaredRowSpans.get(cell) || cell.rowSpan;
  }

  /* ── the grid walk (R-7.4, R-7.5) ──────────────────────────────────────── */

  // Walked as a grid, not as cell lists: a rowspan leaves later rows short,
  // and mapping cells straight across would shift every value in them one
  // column left (observed in the savings-plan table).
  //
  // It takes plain descriptors rather than DOM nodes — { skip, cells: [{ v,
  // rowSpan, colSpan }] } — so the walk is a pure function and the rowspan,
  // colspan and filtered-row cases are testable without a browser. tableRows
  // below is the thin adapter that reads those descriptors off a table.
  function gridRows(width, rows) {
    var out = [], carry = [];
    rows.forEach(function (r) {
      var row = [], z;
      for (z = 0; z < width; z++) row[z] = '';
      var col = 0, i = 0, cells = r.cells;
      while (col < width) {
        var held = carry[col];
        if (held && held.left > 0) { // an earlier row's cell still covers this column
          row[col] = held.v; held.left--;
          col += held.span;
          continue;
        }
        if (i >= cells.length) { col++; continue; }
        var td = cells[i++], span = td.colSpan || 1, down = td.rowSpan || 1;
        row[col] = td.v;
        if (down > 1) carry[col] = { v: row[col], left: down - 1, span: span };
        col += span;
      }
      // a filtered-out row still consumes a grid row, so the walk above runs
      // for every row and only the output is skipped
      if (!r.skip) out.push(row);
    });
    return out;
  }

  // The rows as they stand: current sort, current filter, current scope. Rows
  // hidden by the row cap are in here, because the cap bounds the viewport and
  // not the data (R-7.1a).
  function tableRows(host, numeric) {
    var tbl = host.querySelector('table.t');
    if (!tbl || !tbl.tHead || !tbl.tHead.rows.length || !tbl.tBodies.length) return [];
    var head = Array.prototype.map.call(tbl.tHead.rows[0].cells, function (th) {
      var c = th.cloneNode(true), i = c.querySelector('.ind');
      if (i && i.parentNode) i.parentNode.removeChild(i);
      return txt(c);
    });
    var body = [];
    each(tbl.tBodies[0].rows, function (r) {
      body.push({
        skip: r.hidden || r.classList.contains('sub'),
        cells: Array.prototype.map.call(r.cells, function (td) {
          return { v: cellValue(td, numeric), rowSpan: declaredRowSpan(td), colSpan: td.colSpan };
        })
      });
    });
    return [head].concat(gridRows(head.length, body));
  }

  // R-7.14 applies to CSV and clipboard TSV alike, so the guard lives here,
  // once, where every exported cell passes through.
  function csvBody(rows) {
    return rows.map(function (r) {
      return r.map(function (v) { return csvCell(guard(v)); }).join(',');
    }).join('\r\n');
  }

  function tsvBody(rows) {
    return rows.map(function (r) {
      return r.map(function (v) { return guard(v).replace(/[\t\r\n]+/g, ' '); }).join('\t');
    }).join('\n');
  }

  /* ── download and clipboard ────────────────────────────────────────────── */

  // Leading BOM for CSV only: without it Excel reads the file as the local
  // codepage and mangles the dashes and middots in the label columns. A BOM in
  // front of JSON breaks strict parsers, so it never goes there (R-7.6).
  //
  // The rule is a function of its own so it can be tested without a Blob: the
  // BOM is written as an escape rather than a literal, because a bare U+FEFF
  // in the source is invisible and the one editor or lint pass that strips it
  // would take the requirement with it and leave no diff a reader could see.
  function exportBody(mime, text) {
    return (mime.indexOf('csv') > -1 ? '\uFEFF' : '') + text;
  }

  function download(name, mime, text) {
    var url = URL.createObjectURL(new Blob([exportBody(mime, text)], { type: mime }));
    var a = document.createElement('a');
    a.href = url; a.download = name; a.rel = 'noopener';
    document.body.appendChild(a); a.click(); a.remove();
    setTimeout(function () { URL.revokeObjectURL(url); }, 5000);
  }

  // The async clipboard needs a secure context; a report opened from disk as
  // file: is not one, so the textarea path is the one that usually runs
  // (R-7.9).
  function copyText(text, btn) {
    var fallback = function () {
      var ta = document.createElement('textarea');
      ta.value = text; ta.setAttribute('readonly', '');
      ta.style.cssText = 'position:fixed;top:-1000px;left:0;opacity:0';
      document.body.appendChild(ta); ta.select();
      var done = false;
      try { done = document.execCommand('copy'); } catch (e) { done = false; }
      ta.remove();
      flash(btn, done ? 'Copied' : 'Copy failed');
    };
    if (navigator.clipboard && window.isSecureContext) {
      navigator.clipboard.writeText(text).then(function () { flash(btn, 'Copied'); }, fallback);
    } else {
      fallback();
    }
  }

  function flash(btn, msg) {
    if (btn._t) { clearTimeout(btn._t); } else { btn._label = btn.textContent; }
    btn.textContent = msg; btn.classList.add('ok');
    btn._t = setTimeout(function () {
      btn.textContent = btn._label; btn.classList.remove('ok'); btn._t = null;
    }, 1500);
  }

  /* ── export filenames (R-7.11) ─────────────────────────────────────────── */

  function slug(s) {
    return String(s).toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
  }

  // <report>_<scope>_<YYYY-MM>. An absent part is dropped rather than left as
  // an empty segment, so a single-scope report is not named "costs__2026-07".
  function fileBase(report, scope, month) {
    return [report, scope, month].filter(function (p) { return p; }).join('_');
  }

  /* ── page-level state read off the markup ──────────────────────────────── */

  function shell() { return document.querySelector('.shell'); }

  function attr(node, name) { return node ? (node.getAttribute(name) || '') : ''; }

  var activeScope = '';
  var activeScopeLabel = '';

  function pageBase() {
    var s = shell();
    return fileBase(attr(s, 'data-report'), activeScope, attr(s, 'data-month'));
  }

  /* ── the row cap (R-6.6, R-6.9) ────────────────────────────────────────── */

  function capOf(host) {
    var n = parseInt(host.getAttribute('data-cap'), 10);
    return isNaN(n) ? 0 : n;
  }

  // A body row that stands for data: not a disclosure row travelling with the
  // row above it, not a pinned total. applyCap and refreshRows must agree on
  // this, or the fold lands somewhere the row count does not describe.
  function isDataRow(r) {
    return !r.classList.contains('sub') && !r.classList.contains('tot');
  }

  // cap is a ROW COUNT, not a pixel height: measure where the first hidden row
  // starts and cut there, so the fold always lands on a row boundary and a
  // table shorter than the cap is never clipped by a few pixels for nothing.
  function applyCap(host, rows) {
    var sc = host.querySelector('.ts'), tbl = host.querySelector('table.t');
    host.classList.remove('cap');
    // tabindex goes on only when the scroller genuinely clips (R-6.9), so it
    // comes off first and is put back below.
    if (sc) { sc.style.maxHeight = ''; sc.removeAttribute('tabindex'); }
    if (!sc || !tbl || !rows || !tbl.tBodies.length) return;
    // The !r.hidden term is a deliberate divergence from modules.md's own
    // snippet, which filters on class alone. A filtered-out row has no box, so
    // its getBoundingClientRect().top is 0; pick one as data[rows] and cut
    // comes out negative and the cap is silently dropped, or — if the reader
    // has scrolled the table top above the viewport — positive garbage. This
    // matches refreshRows below, which has always respected r.hidden. Upstream
    // defect, not drift.
    var data = Array.prototype.filter.call(tbl.tBodies[0].rows, function (r) {
      return isDataRow(r) && !r.hidden;
    });
    if (data.length <= rows) return; // nothing to hide
    var top = tbl.getBoundingClientRect().top;
    var cut = data[rows].getBoundingClientRect().top - top; // includes the header
    if (cut <= 0) return;
    sc.style.maxHeight = Math.ceil(cut + sc.offsetHeight - sc.clientHeight) + 'px';
    sc.setAttribute('tabindex', '0'); // keyboard scrolling
    host.classList.add('cap');
  }

  // R-6.14: the count is measured, never assumed, and the "scroll for the
  // rest" suffix is measured too — it appears when the scroller really clips.
  function refreshRows(host) {
    var out = host.querySelector('.tact .rows'), body = host.querySelector('tbody');
    if (!out || !body) return;
    var total = 0, shown = 0;
    each(body.rows, function (r) {
      if (!isDataRow(r)) return;
      total++; if (!r.hidden) shown++;
    });
    var sc = host.querySelector('.ts');
    var clipped = !!sc && sc.scrollHeight - sc.clientHeight > 2;
    out.textContent = (shown === total ? cnt(total) + ' rows' : cnt(shown) + ' of ' + cnt(total) + ' rows')
      + (clipped ? ' · scroll for the rest' : '');
  }

  // A table measures to nothing while its panel is hidden, so every reveal and
  // every resize has to measure again.
  function measureTable(host) {
    applyCap(host, capOf(host));
    refreshRows(host);
  }

  function measure() {
    each(document.querySelectorAll('.tw'), measureTable);
  }

  /* ── sort (R-6.10 to R-6.13) ───────────────────────────────────────────── */

  function sortBy(host, tbl, heads, th, idx) {
    var body = tbl.tBodies[0];
    var groups = [], totals = [];
    var group;
    each(body.rows, function (r) {
      if (r.classList.contains('sub')) { // travels with the row above it
        if (group) group.push(r);
        return;
      }
      group = [r];
      if (r.classList.contains('tot')) { totals.push(group); return; }
      var text = '', col = 0;
      for (var i = 0; i < r.cells.length; i++) {
        var cell = r.cells[i];
        if (idx < col + cell.colSpan) {
          text = cellValue(cell, false);
          break;
        }
        col += cell.colSpan;
      }
      groups.push({ rows: group, text: text, number: numOf(text) });
    });

    // aria-sort is the direction state as well as the announcement, so the two
    // cannot drift.
    var asc = th.getAttribute('aria-sort') !== 'ascending';
    groups.sort(function (a, b) {
      if (a.number !== null && b.number !== null) return asc ? a.number - b.number : b.number - a.number;
      if (a.number !== null) return -1;
      if (b.number !== null) return 1;
      return asc ? a.text.localeCompare(b.text) : b.text.localeCompare(a.text);
    });
    function moveGroup(rows) { rows.forEach(function (r) { body.appendChild(r); }); }
    groups.forEach(function (g) { moveGroup(g.rows); });
    totals.forEach(moveGroup); // pinned last

    // R-6.12: header markup is never rewritten. Only the indicator span is
    // appended or removed; rewriting th.textContent would take the label, any
    // nested markup and the indicator with it.
    each(heads, function (x) {
      x.setAttribute('aria-sort', 'none');
      var i = x.querySelector('.ind');
      if (i && i.parentNode) i.parentNode.removeChild(i);
    });
    th.setAttribute('aria-sort', asc ? 'ascending' : 'descending');
    var ind = document.createElement('span');
    ind.className = 'ind';
    ind.textContent = asc ? ASC_GLYPH : DESC_GLYPH;
    th.appendChild(ind);

    // R-6.10: a capped table left mid-scroll after a sort shows an arbitrary
    // slice of the new order.
    var sc = host.querySelector('.ts');
    if (sc) sc.scrollTop = 0;
    measureTable(host);
  }

  // R-6.11: bound per table, never wireSort(document). A document-wide pass
  // re-binds on every scope change, after which a click sorts twice and
  // appears to do nothing.
  function wireSort(host) {
    var tbl = host.querySelector('table.t');
    if (!tbl || !tbl.tHead || !tbl.tBodies.length) return;
    var heads = tbl.querySelectorAll('th[data-sort]');
    each(heads, function (th) {
      var idx = Array.prototype.indexOf.call(th.parentNode.children, th);
      var run = function () { sortBy(host, tbl, heads, th, idx); };
      th.addEventListener('click', run);
      // R-10.3: operable by keyboard. Go gave the header tabindex="0".
      th.addEventListener('keydown', function (e) {
        if (e.key === 'Enter' || e.key === ' ' || e.key === 'Spacebar') {
          e.preventDefault();
          run();
        }
      });
    });
  }

  /* ── disclosure rows ───────────────────────────────────────────────────── */

  function showDetails(row, visible) {
    for (var detail = row.nextElementSibling; detail && detail.classList.contains('sub'); detail = detail.nextElementSibling) {
      detail.hidden = !visible;
    }
  }

  function visibleRowSpan(rows, start, span) {
    var count = 0, end = Math.min(rows.length, start + span);
    for (var i = start; i < end; i++) {
      if (!rows[i].hidden) count++;
    }
    return count;
  }

  // The browser skips hidden rows when laying out a span. Shorten it without
  // changing which rows belong to the declared group, even across filter runs.
  function syncRowSpans(body) {
    var rows = body.rows;
    each(body.querySelectorAll('td[rowspan]'), function (cell) {
      var row = cell.parentElement;
      if (row.hidden) return;
      var span = declaredRowSpan(cell);
      if (span <= 1) return;
      var visible = visibleRowSpan(rows, row.sectionRowIndex, span);
      if (cell.rowSpan !== visible) {
        declaredRowSpans.set(cell, span);
        cell.rowSpan = visible;
      }
    });
  }

  function wireTwist(host) {
    var buttons = host.querySelectorAll('button.twist');
    if (!buttons.length) return;
    var body = buttons[0].closest('tbody');
    each(buttons, function (b) {
      var row = b.closest('tr');
      showDetails(row, false);
      b.hidden = false;
      b.addEventListener('click', function () {
        var open = row.classList.toggle('on');
        showDetails(row, open);
        syncRowSpans(body);
        b.textContent = open ? '▾' : '▸';
        b.setAttribute('aria-expanded', open ? 'true' : 'false');
        measureTable(host);
      });
    });
    syncRowSpans(body);
  }

  /* ── filter ────────────────────────────────────────────────────────────── */

  // Rows joined by a rowspan must stay visible or hidden together. An
  // overlapping span can extend the group beyond its first row's cells.
  function filterRowGroups(rows, spanOf, matches, apply) {
    for (var start = 0; start < rows.length;) {
      var end = start + 1, hit = false;
      for (var i = start; i < end; i++) {
        end = Math.min(rows.length, Math.max(end, i + spanOf(rows[i])));
        hit = hit || matches(rows[i]);
      }
      for (var j = start; j < end; j++) apply(rows[j], hit);
      start = end;
    }
  }

  function rowSpanOf(row) {
    var span = 1;
    each(row.cells, function (cell) { span = Math.max(span, declaredRowSpan(cell)); });
    return span;
  }

  // The bar carries data-filter (the table id) and data-noun, so the id
  // convention lives in Go alone and is not duplicated here.
  function wireFilter(bar) {
    var input = bar.querySelector('input');
    var out = bar.querySelector('.rc');
    var host = el(bar.getAttribute('data-filter'));
    var noun = bar.getAttribute('data-noun') || 'rows';
    if (!input || !host) return;
    var apply = function () {
      var q = input.value.toLowerCase(), shown = 0, total = 0;
      var body = host.querySelector('tbody');
      if (!body) return;
      function applyRow(r, hit) {
        if (!isDataRow(r)) return;
        total++;
        r.hidden = !hit;
        showDetails(r, hit && r.classList.contains('on'));
        if (hit) shown++;
      }
      if (!q) {
        each(body.rows, function (r) { applyRow(r, true); });
      } else {
        filterRowGroups(body.rows, rowSpanOf, function (r) {
          // A pinned total keeps the rows that supply its spanning cells visible.
          return isDataRow(r) ? r.textContent.toLowerCase().indexOf(q) !== -1 : r.classList.contains('tot');
        }, applyRow);
      }
      syncRowSpans(body);
      if (out) {
        out.textContent = shown === total
          ? cnt(total) + ' ' + noun
          : cnt(shown) + ' of ' + cnt(total) + ' ' + noun;
      }
      measureTable(host);
    };
    input.addEventListener('input', apply);
    apply();
  }

  /* ── per-table export ──────────────────────────────────────────────────── */

  function wireExport(host) {
    each(host.querySelectorAll('.acts button'), function (b) {
      b.addEventListener('click', function () {
        // R-7.1b: one value rule for both. A clipboard paste arriving as text
        // while the download arrives as numbers is a difference with no reason
        // behind it. (The mockup passes false for copy; this corrects it.)
        var rows = tableRows(host, true);
        if (b.getAttribute('data-act') === 'copy') {
          copyText(tsvBody(rows), b);
        } else {
          var name = host.getAttribute('data-name') || host.id || 'table';
          download(pageBase() + '_' + slug(name) + '.csv', CSV_MIME, csvBody(rows));
        }
      });
    });
  }

  /* ── scope tabs (R-2.13, R-11.5) ───────────────────────────────────────── */

  // Not a port. The mockup builds its scope panels in script; this is the
  // reverse. Every panel is in the HTML and visible, and the script hides the
  // inactive ones on load — so with JavaScript off the reader gets every scope
  // stacked under its heading: longer, complete and readable, rather than one
  // arbitrary scope with no sign that three more exist.
  function wireScopes() {
    var strip = el('scopes');
    var tabs = strip ? strip.querySelectorAll('[role="tab"]') : [];
    if (!strip || !tabs.length) {
      // A single-scope report has no tab strip and nothing to hide.
      var only = document.querySelector('.scope-panel');
      activeScope = attr(only, 'data-scope');
      return;
    }

    var current = tabs[0];

    function panelOf(tab) { return el(tab.getAttribute('aria-controls')); }
    var rail = document.querySelectorAll('.contents [data-rail-panel]');

    function select(tab) {
      current = tab;
      each(tabs, function (t) {
        var on = t === tab, p = panelOf(t);
        t.setAttribute('aria-selected', on ? 'true' : 'false');
        t.tabIndex = on ? 0 : -1; // one tab stop for the whole strip
        // The hidden ATTRIBUTE, never an inline display:none. Nothing in a
        // stylesheet can undo an inline style, and the print listeners below
        // have to be able to take the hiding off again (R-11.5).
        if (!p) return;
        if (on) p.removeAttribute('hidden');
        else p.setAttribute('hidden', '');
      });
      var panelID = tab.getAttribute('aria-controls');
      each(rail, function (item) {
        item.hidden = item.getAttribute('data-rail-panel') !== panelID;
      });
      activeScope = tab.getAttribute('data-scope') || '';
      activeScopeLabel = txt(tab);
      measure(); // the revealed panel's tables measured to nothing while hidden
    }

    function selectFromTab(tab) {
      if (tab === current) return; // keep a section link when reselecting its tab
      select(tab);
      var id = tab.getAttribute('aria-controls');
      window.history.replaceState(window.history.state, '', '#' + encodeURIComponent(id));
    }

    // Selects the scope containing the fragment's target and reports whether
    // there was one. Shared sections and unknown ids are not in any scope.
    function selectFragment() {
      var id = window.location.hash.slice(1);
      // Read the hash directly: :target is not set yet at startup in WebKit.
      try { id = decodeURIComponent(id); } catch (_) { /* Keep a malformed fragment literal. */ }
      var target = id ? el(id) : null;
      for (var i = 0; target && i < tabs.length; i++) {
        var panel = panelOf(tabs[i]);
        if (panel && panel.contains(target)) {
          select(tabs[i]);
          // The browser may have tried to scroll while this panel was hidden.
          target.scrollIntoView();
          return true;
        }
      }
      return false;
    }

    each(tabs, function (t, i) {
      t.addEventListener('click', function () { selectFromTab(t); });
      t.addEventListener('keydown', function (e) {
        var last = tabs.length - 1, n = -1;
        if (e.key === 'ArrowRight') n = (i + 1) % tabs.length;
        else if (e.key === 'ArrowLeft') n = (i + last) % tabs.length;
        else if (e.key === 'Home') n = 0;
        else if (e.key === 'End') n = last;
        if (n < 0) return;
        e.preventDefault();
        selectFromTab(tabs[n]);
        tabs[n].focus();
      });
    });

    if (!selectFragment()) select(current);
    // A later shared or unknown fragment leaves the active scope alone.
    window.addEventListener('hashchange', selectFragment);

    // R-11.5: a PDF carries every scope. report.css's @media print block has
    // no scope rules, because the hiding is a script concern — so this is what
    // returns the page to its unscripted state for the duration of a print. A
    // reader who receives a PDF cannot click a tab to find the rest.
    window.addEventListener('beforeprint', function () {
      strip.setAttribute('hidden', '');
      each(tabs, function (t) {
        var p = panelOf(t);
        if (p) p.removeAttribute('hidden');
      });
    });
    window.addEventListener('afterprint', function () {
      strip.removeAttribute('hidden');
      select(current);
    });
  }

  /* ── page-level export ─────────────────────────────────────────────────── */

  // Every .tw in document order that is not inside a hidden scope panel: the
  // bundle is the page as it stands, for the scope on screen.
  function pageTables() {
    return Array.prototype.filter.call(document.querySelectorAll('.tw'), function (host) {
      return !host.closest('.scope-panel[hidden]');
    });
  }

  function tableLabel(host) {
    var band = host.closest('.band');
    var head = band ? band.querySelector('header h2') : null;
    return txt(head) || host.getAttribute('data-name') || host.id || 'Table';
  }

  // R-7.12: the bundle begins with a provenance block. It is read off the
  // masthead rather than restated here, so the CSV says what the page says:
  // the title, the scope on screen, then every metadata pair the report
  // published — reporting month, metric and generated-at among them.
  function provenanceRows() {
    var rows = [['Report', txt(document.querySelector('.masthead h1'))]];
    if (activeScopeLabel || activeScope) rows.push(['Scope', activeScopeLabel || activeScope]);
    each(document.querySelectorAll('.masthead dl div'), function (d) {
      var dt = d.querySelector('dt'), dd = d.querySelector('dd');
      if (dt && dd) rows.push([txt(dt), txt(dd)]);
    });
    return rows;
  }

  function allTablesCsv() {
    var parts = [csvBody(provenanceRows())];
    pageTables().forEach(function (host) {
      var rows = tableRows(host, true);
      if (!rows.length) return;
      parts.push(csvBody([[tableLabel(host)]]) + '\r\n' + csvBody(rows));
    });
    return parts.join('\r\n\r\n') + '\r\n';
  }

  // The JSON island verbatim: R-7.3 wants the struct core/ assembled,
  // marshalled once, not a second serialisation that can drift from it.
  // Reparsing and restringifying here would be exactly that.
  function sourceData() {
    var island = el('source-data');
    return island ? island.textContent : null;
  }

  function wirePageExport() {
    var csv = el('dl-csv');
    if (csv) {
      csv.addEventListener('click', function () {
        download(pageBase() + '_all-tables.csv', CSV_MIME, allTablesCsv());
      });
    }
    var json = el('dl-json');
    if (!json) return;
    var data = sourceData();
    if (data === null) {
      json.hidden = true; // no island, nothing to hand over
      return;
    }
    json.addEventListener('click', function () {
      var s = shell();
      download(fileBase(attr(s, 'data-report'), '', attr(s, 'data-month')) + '_source-data.json',
        JSON_MIME, data);
    });
  }

  /* ── init ──────────────────────────────────────────────────────────────── */

  function init() {
    each(document.querySelectorAll('.tw'), function (host) {
      wireSort(host);
      wireTwist(host);
      wireExport(host);
    });
    each(document.querySelectorAll('.tbar[data-filter]'), function (bar) { wireFilter(bar); });
    wireScopes();
    wirePageExport();
    measure();

    var t = null;
    window.addEventListener('resize', function () {
      clearTimeout(t);
      t = setTimeout(measure, 120);
    });
  }

  if (typeof document !== 'undefined') {
    if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', init);
    else init();
  }

  /* Node test shim. report.test.js covers what can be decided without a
     document; the DOM-driven half is Task 11's headless-Chrome harness.

     cellValue and tableRows are exported but NOT covered by report.test.js:
     both take DOM nodes, so Task 11 is where cellValue's data-x, .sb em and
     strip branches (R-7.8) and tableRows' adapter half are exercised. Their
     pure cores — cellText and gridRows — are covered here. */
  if (typeof module !== 'undefined') {
    module.exports = {
      numOf: numOf, csvCell: csvCell, guard: guard, cellText: cellText,
      cellValue: cellValue, gridRows: gridRows, tableRows: tableRows,
      filterRowGroups: filterRowGroups, visibleRowSpan: visibleRowSpan,
      csvBody: csvBody, tsvBody: tsvBody, exportBody: exportBody,
      slug: slug, fileBase: fileBase
    };
  }
})();
