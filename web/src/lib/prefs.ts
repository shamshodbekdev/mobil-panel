/**
 * Theme and language are shared across xosting.net sites through cookies on
 * .xosting.net, so a choice made in the dashboard applies here too.
 */
export function writeSharedPref(name: string, value: string) {
  try {
    const host = window.location.hostname;
    const domain = host === "xosting.net" || host.endsWith(".xosting.net") ? "; domain=.xosting.net" : "";
    const secure = window.location.protocol === "https:" ? "; secure" : "";
    document.cookie = `${name}=${encodeURIComponent(value)}; path=/; max-age=31536000; samesite=lax${domain}${secure}`;
  } catch {
    /* the choice stays for this page only */
  }
}
