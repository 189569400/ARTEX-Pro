const MILLION_DECIMAL_PLACES = 6;

export function tokensFromMillions(value: string | number): number | null {
  const raw = String(value).trim();
  if (raw === "") return 0;
  const match = /^\+?(\d*)(?:\.(\d*))?(?:[eE]([+-]?\d+))?$/.exec(raw);
  if (!match || (!match[1] && !match[2])) return null;

  // Decimal shifting keeps exact token amounts exact. Underflow must never turn a positive cap into unlimited.
  const [, whole, fraction = "", exponent = "0"] = match;
  const digits = (whole + fraction).replace(/^0+/, "");
  if (!digits) return 0;
  const shift = Number(exponent);
  if (!Number.isSafeInteger(shift)) return null;
  const places = digits.length - fraction.length + MILLION_DECIMAL_PLACES + shift;
  if (!Number.isSafeInteger(places) || places > String(Number.MAX_SAFE_INTEGER).length) return null;
  if (places <= 0) return 1;
  const integer = Number(digits.slice(0, places).padEnd(places, "0"));
  const tokens = /[1-9]/.test(digits.slice(places)) ? integer + 1 : integer;
  return Number.isSafeInteger(tokens) ? tokens : null;
}
