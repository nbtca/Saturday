const messages = /* locales */;
const substitutions = new WeakMap();
function language(tag) {
  return /^zh(-|$)/i.test(tag) ? "zh-CN" : "en";
}
const preferred = navigator.languages?.find(tag => /^(en|zh)(-|$)/i.test(tag));
let locale = language(preferred || navigator.language);
function t(key, args = {}) {
  const message = messages[locale][key] ?? messages.en[key] ?? key;
  return message.replace(/\{(\w+)\}/g, (_, name) => args[name]);
}
function translate(el) {
  const { i18n, placeholder, aria, alt } = el.dataset;
  const args = substitutions.get(el);
  if (i18n) el.textContent = t(i18n, args);
  if (placeholder) el.placeholder = t(placeholder);
  if (aria) el.setAttribute("aria-label", t(aria));
  if (alt) el.alt = t(alt, args);
}
// Bind messages to individual nodes so changing language preserves input and focus.
function message(el, key, args) {
  el.dataset.i18n = key;
  substitutions.set(el, args);
  if (key) translate(el);
  else el.textContent = "";
}
function applyLanguage() {
  document.documentElement.lang = locale;
  document.querySelectorAll("[data-i18n],[data-placeholder],[data-aria],[data-alt]").forEach(translate);
}
applyLanguage();
addEventListener("message", ({ source, data }) => {
  if (source !== parent || data?.jsonrpc !== "2.0") return;
  const context = data.id === 1 ? data.result?.hostContext :
    data.method === "ui/notifications/host-context-changed" ? data.params : null;
  if (!context?.locale || language(context.locale) === locale) return;
  locale = language(context.locale);
  applyLanguage();
  dispatchEvent(new Event("localechange"));
});
