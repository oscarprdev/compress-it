/** Numbers follow the page language, so they read the same as the words around them. */
const LOCALE = globalThis.document?.documentElement.lang || 'en';
const plurals = new Intl.PluralRules(LOCALE);
const integer = new Intl.NumberFormat(LOCALE);
const decimal = new Intl.NumberFormat(LOCALE, { maximumFractionDigits: 1 });
const change = new Intl.NumberFormat(LOCALE, { style: 'percent', signDisplay: 'exceptZero' });

/**
 * Picks the singular or plural form for a count and puts the count in it.
 * @param {number} n
 * @param {{ one: string, other: string }} forms Each may hold {n} where the count goes.
 */
export function plural(n, forms) {
  const form = plurals.select(n) === 'one' ? forms.one : forms.other;
  return form.replace('{n}', integer.format(n));
}

/** @param {number} n */
export function formatNumber(n) {
  return integer.format(n);
}

/** @param {number} bytes */
export function formatBytes(bytes) {
  if (bytes < 1024) return `${integer.format(bytes)} B`;
  const units = ['KB', 'MB', 'GB'];
  let value = bytes / 1024;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${(value < 10 ? decimal : integer).format(value)} ${units[unit]}`;
}

/** Percentage saved, negative when the file got heavier. */
export function savedPercent(original, output) {
  if (!original) return 0;
  return Math.round((1 - output / original) * 100);
}

/**
 * How the size changed, as a signed percentage: "−42%" when the file got
 * lighter, "+3%" when it got heavier.
 * @param {number} original
 * @param {number} output
 */
export function formatChange(original, output) {
  return change.format(-savedPercent(original, output) / 100).replace('-', '−');
}

/** @param {string} name */
export function extensionOf(name) {
  const dot = name.lastIndexOf('.');
  return dot > 0 ? name.slice(dot + 1).toUpperCase() : 'FILE';
}
