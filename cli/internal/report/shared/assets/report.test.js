/* Unit tests for the behaviour layer's pure functions.
 *
 * Run with `node --test report.test.js`; the Go test TestNodeUnitTests shells
 * out to exactly that, so `make test` is the only gate there is.
 *
 * Scope: everything in report.js that can be decided without a document. The
 * DOM-driven half — applyCap's measurement, the sort rebind, the scope tabs,
 * the clipboard fallback — is Task 11's headless-Chrome harness and is
 * deliberately not shimmed here: a hand-written fake DOM would assert that the
 * fake behaves, not that a browser does.
 */

'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');

const {
  numOf, csvCell, guard, cellText, gridRows, csvBody, tsvBody, exportBody,
  filterRowGroups, visibleRowSpan,
  slug, fileBase,
} = require('./report.js');

/* ── numOf: the parse-back contract (formatting.md § 7) ──────────────────── */

test('numOf reverses every formatter', () => {
  assert.equal(numOf('$4.90M'), 4900000);
  assert.equal(numOf('$580K'), 580000);
  assert.equal(numOf('$1.09B'), 1090000000);
  assert.equal(numOf('$1.07B'), 1070000000);
  assert.equal(numOf('$412'), 412);
  assert.equal(numOf('$1,196,500'), 1196500);
  assert.equal(numOf('−$1,670'), -1670);
  assert.equal(numOf('+$25,800'), 25800);
  assert.equal(numOf('+7.0%'), 7);
  assert.equal(numOf('−42.8%'), -42.8);
  assert.equal(numOf('2,596'), 2596);
  assert.equal(numOf('1.09M'), 1090000);
});

test('numOf strips the two sort glyphs and nothing else stands in for them', () => {
  // ▴ and ▾ are the exact pair the indicator writes.
  assert.equal(numOf('2,596 ▴'), 2596);
  assert.equal(numOf('2,596 ▾'), 2596);
  assert.equal(numOf('$4.90M ▴'), 4900000);
  assert.equal(numOf('$4.90M ▾'), 4900000);

  // And this is how a glyph swap fails: the glyph is left in the string, the
  // string no longer parses whole, and the column silently degrades to text
  // in every sort and every export. It used to be worse — parseFloat took the
  // numeric prefix and the column exported 4.9 where the report said $4.90M.
  assert.equal(numOf('$4.90M ↑'), null);
});

test('numOf returns null for text, so the column sorts alphabetically', () => {
  assert.equal(numOf('Amazon EC2'), null);
  assert.equal(numOf(''), null);
  assert.equal(numOf('—'), null);
  assert.equal(numOf('n/a'), null);
});

test('numOf requires the whole string to parse, not a numeric prefix', () => {
  // A date is the case that mattered: parseFloat('2026-05-23') is 2026 for
  // every row in the column, Array.sort is stable, and the Date column's sort
  // moved nothing in either direction while the glyph and aria-sort flipped.
  // null puts it on formatting.md § 7's localeCompare fallback, where ISO 8601
  // sorts chronologically.
  assert.equal(numOf('2026-05-23'), null);
  assert.equal(numOf('2026-07'), null);
  assert.equal(numOf('1+2'), null);
  assert.equal(cellText('-2+3', true), '-2+3');
  assert.equal(numOf('+7.0%'), 7);

  // A ranked key cell: the badge and the name run together in textContent.
  // It exports as "Amazon EC2" and used to sort as the number 1.
  assert.equal(numOf('01Amazon EC2'), null);

  // Still numbers, and still the formatters' own output.
  assert.equal(numOf('6.7%'), 6.7);
  assert.equal(numOf('$4.90M'), 4900000);
  assert.equal(numOf('−$1,670'), -1670);
  assert.equal(numOf('.5'), 0.5);
  assert.equal(numOf('-'), null, 'a lone sign is not a number');
});

test('numOf parses finite decimal exponents without accepting expressions', () => {
  assert.equal(numOf('1e-7'), numOf('0.0000001'));
  assert.equal(numOf('+2E+3'), 2000);
  assert.equal(cellText('1.00E-7', true), '1e-7');
  assert.equal(numOf('-2.5e-3'), -0.0025);
  assert.equal(numOf('1e309'), null);
  assert.equal(numOf('1e2K'), null);
  assert.equal(numOf('1e2+3'), null);
  assert.equal(numOf('1e+'), null);
});

/* ── csvCell: R-7.10 quoting ─────────────────────────────────────────────── */

test('csvCell quotes only what needs quoting', () => {
  assert.equal(csvCell('plain'), 'plain');
  assert.equal(csvCell('a,b'), '"a,b"');
  assert.equal(csvCell('say "hi"'), '"say ""hi"""');
  assert.equal(csvCell('a\nb'), '"a\nb"');
  assert.equal(csvCell('a\rb'), '"a\rb"');
  assert.equal(csvCell('-1670'), '-1670', 'a bare number is never quoted');
});

/* ── guard: R-7.14 formula neutralisation ────────────────────────────────── */

test('guard neutralises every formula lead-in', () => {
  assert.equal(guard('=HYPERLINK("x")'), '\'=HYPERLINK("x")');
  assert.equal(guard('+cmd|calc'), "'+cmd|calc");
  assert.equal(guard('@SUM(A1)'), "'@SUM(A1)");
  assert.equal(guard('-2+3'), "'-2+3");
  assert.equal(guard('\tlead'), "'\tlead");
  assert.equal(guard('\rlead'), "'\rlead");
});

test('guard leaves a converted number alone', () => {
  // R-7.14: the rule is for cells that stayed text. -179839 is what numOf
  // handed back, and an apostrophe in front of it makes Excel read a number
  // as a label.
  assert.equal(guard('-179839'), '-179839');
  assert.equal(guard('-1.5'), '-1.5');
  assert.equal(guard('+42'), '+42');
  assert.equal(guard('-1e+21'), '-1e+21');
});

test('guard leaves ordinary text alone', () => {
  assert.equal(guard('Amazon EC2'), 'Amazon EC2');
  assert.equal(guard('2026-07'), '2026-07');
});

/* ── cellText: R-7.7 value rules ─────────────────────────────────────────── */

test('cellText parses a numeric column back to a raw number', () => {
  assert.equal(cellText('$4.90M', true), '4900000');
  assert.equal(cellText('−$1,670', true), '-1670');
  assert.equal(cellText('91.3%', true), '91.3');
});

test('cellText exports a placeholder dash as empty, not as a dash', () => {
  assert.equal(cellText('—', true), '');
  assert.equal(cellText('–', true), '');
  assert.equal(cellText('−', true), '');
  assert.equal(cellText('-', true), '');
  assert.equal(cellText('—', false), '—', 'a dash in a text column is text');
});

test('cellText normalises U+2212 to ASCII even when it does not parse', () => {
  assert.equal(cellText('−$1,670', false), '-$1,670');
  assert.equal(cellText('mc-use1-01', false), 'mc-use1-01');
});

test('cellText collapses whitespace', () => {
  assert.equal(cellText('  Red  Hat \n OpenShift  ', false), 'Red Hat OpenShift');
});

test('cellText leaves unparseable text in a numeric column as text', () => {
  assert.equal(cellText('Amazon EC2', true), 'Amazon EC2');
});

/* ── gridRows: R-7.4 and R-7.5, the grid walk ────────────────────────────── */

function cell(v, rowSpan, colSpan) {
  return { v: v, rowSpan: rowSpan || 1, colSpan: colSpan || 1 };
}

test('gridRows honours rowspan, so a spanned row is not shifted left (R-7.4)', () => {
  // The savings-plan shape: a payer column spanning three metric rows.
  const rows = [
    { cells: [cell('prod', 3), cell('Eligible'), cell('1'), cell('2')] },
    { cells: [cell('Covered'), cell('3'), cell('4')] },
    { cells: [cell('Utilization'), cell('5'), cell('6')] },
    { cells: [cell('stg', 2), cell('Eligible'), cell('7'), cell('8')] },
    { cells: [cell('Covered'), cell('9'), cell('10')] },
  ];
  assert.deepEqual(gridRows(4, rows), [
    ['prod', 'Eligible', '1', '2'],
    ['prod', 'Covered', '3', '4'],
    ['prod', 'Utilization', '5', '6'],
    ['stg', 'Eligible', '7', '8'],
    ['stg', 'Covered', '9', '10'],
  ]);
});

test('gridRows honours colspan, leaving the covered columns empty', () => {
  const rows = [
    { cells: [cell('a'), cell('b'), cell('1'), cell('2')] },
    { cells: [cell('Total', 1, 2), cell('3'), cell('4')] },
  ];
  assert.deepEqual(gridRows(4, rows), [
    ['a', 'b', '1', '2'],
    ['Total', '', '3', '4'],
  ]);
});

test('gridRows walks a filtered-out row that declares a span (R-7.5)', () => {
  // The hidden row owns the rowspan the visible row below it depends on. Skip
  // the walk rather than just the output and the group label vanishes.
  const rows = [
    { skip: true, cells: [cell('G1', 2), cell('a'), cell('1')] },
    { cells: [cell('b'), cell('2')] },
  ];
  assert.deepEqual(gridRows(3, rows), [['G1', 'b', '2']]);
});

test('gridRows lets a span expire across a filtered-out row (R-7.5)', () => {
  // The span covers rows 0 and 1; row 1 is hidden. Row 2 starts a new group,
  // so it must not inherit the expired carry.
  const rows = [
    { cells: [cell('G', 2), cell('a'), cell('1')] },
    { skip: true, cells: [cell('b'), cell('2')] },
    { cells: [cell('H'), cell('c'), cell('3')] },
  ];
  assert.deepEqual(gridRows(3, rows), [
    ['G', 'a', '1'],
    ['H', 'c', '3'],
  ]);
});

test('closing detail rows shortens the layout span without changing the export grid', () => {
  const rows = [
    { cells: [cell('Production', 4), cell('Compute'), cell('1')] },
    { skip: true, hidden: true, cells: [cell('Detail 1', 1, 2)] },
    { skip: true, hidden: true, cells: [cell('Detail 2', 1, 2)] },
    { cells: [cell('Network'), cell('2')] },
    { cells: [cell('Staging'), cell('Storage'), cell('3')] },
  ];
  const exported = [['Production', 'Compute', '1'], ['Production', 'Network', '2'], ['Staging', 'Storage', '3']];
  assert.equal(visibleRowSpan(rows, 0, 4), 2);
  assert.deepEqual(gridRows(3, rows), exported);
  rows[1].hidden = rows[2].hidden = false;
  assert.equal(visibleRowSpan(rows, 0, 4), 4);
  assert.deepEqual(gridRows(3, rows), exported);
});

test('gridRows pads a short row to the full width', () => {
  const rows = [{ cells: [cell('a'), cell('1')] }];
  assert.deepEqual(gridRows(4, rows), [['a', '1', '', '']]);
});

test('gridRows consumes a trailing rowspan through a short row', () => {
  const rows = [
    { cells: [cell('a'), cell('b'), cell('G', 2)] },
    { cells: [cell('x')] },
    { cells: [cell('y'), cell('z'), cell('H')] },
  ];
  assert.deepEqual(gridRows(3, rows), [['a', 'b', 'G'], ['x', '', 'G'], ['y', 'z', 'H']]);
});

test('filter retains complete rowspan groups, not neighbouring rows', () => {
  const rows = [
    { text: 'Production', span: 2 },
    { text: 'Compute', span: 2 },
    { text: 'Storage', span: 1 },
    { text: 'Staging', span: 1 },
  ];
  function visible(query) {
    const shown = [];
    filterRowGroups(rows, r => r.span, r => r.text.includes(query), (r, show) => {
      if (show) shown.push(r.text);
    });
    return shown;
  }
  assert.deepEqual(visible('Production'), ['Production', 'Compute', 'Storage']);
  assert.deepEqual(visible('Storage'), ['Production', 'Compute', 'Storage']);
  assert.deepEqual(visible('Staging'), ['Staging']);
  assert.deepEqual(visible('missing'), []);
});

/* ── csvBody / tsvBody ───────────────────────────────────────────────────── */

test('csvBody joins with CRLF and quotes per R-7.10', () => {
  assert.equal(csvBody([['a', 'b'], ['c', 'd']]), 'a,b\r\nc,d');
  assert.equal(csvBody([['a,b', 'say "hi"']]), '"a,b","say ""hi"""');
});

test('tsvBody joins with tabs and newlines and scrubs embedded control characters', () => {
  assert.equal(tsvBody([['a', 'b'], ['c', 'd']]), 'a\tb\nc\td');
  assert.equal(tsvBody([['a\tb']]), 'a b');
  assert.equal(tsvBody([['a\r\nb']]), 'a b');
});

test('both exports neutralise formulas, because both land in a spreadsheet (R-7.14)', () => {
  assert.equal(csvBody([['=HYPERLINK("x")']]), '"\'=HYPERLINK(""x"")"');
  assert.equal(tsvBody([['@SUM(A1)']]), "'@SUM(A1)");
  assert.equal(csvBody([['+cmd|calc']]), "'+cmd|calc");
});

test('the numeric conversion runs before the formula guard (R-7.14)', () => {
  // The order the pipeline actually runs in: numOf turns the printed value
  // into a number, and only then does the guard see it.
  const converted = String(numOf('−$179,839'));
  assert.equal(converted, '-179839');
  assert.equal(csvBody([[converted]]), '-179839', 'a converted number must not gain an apostrophe');
  assert.equal(tsvBody([[converted]]), '-179839');

  // Same cell, still text because its column is not numeric: it is guarded,
  // and then quoted for the comma it still carries (R-7.10).
  assert.equal(csvBody([[cellText('−$179,839', false)]]), '"\'-$179,839"');
});

/* ── the BOM rule: R-7.6 ─────────────────────────────────────────────────── */

test('a CSV download carries a UTF-8 BOM and a JSON download does not', () => {
  // Without it Excel reads the file as the local codepage and mangles the
  // dashes in the label columns; in front of JSON it breaks strict parsers.
  assert.equal(exportBody('text/csv;charset=utf-8', 'a,b'), '﻿a,b');
  assert.equal(exportBody('application/json', '{"a":1}'), '{"a":1}');
  assert.equal(exportBody('text/plain', 'a'), 'a');
});

/* ── export filenames: R-7.11 ────────────────────────────────────────────── */

test('slug reduces a label to a filename part', () => {
  assert.equal(slug('Cost by account'), 'cost-by-account');
  assert.equal(slug('Savings Plans — 2026'), 'savings-plans-2026');
  assert.equal(slug('  Fleet  '), 'fleet');
});

test('fileBase builds <report>_<scope>_<YYYY-MM> and drops an absent part', () => {
  assert.equal(fileBase('costs', 'all', '2026-07'), 'costs_all_2026-07');
  assert.equal(fileBase('costs', '', '2026-07'), 'costs_2026-07');
  assert.equal(fileBase('costs', 'all', ''), 'costs_all');
});
