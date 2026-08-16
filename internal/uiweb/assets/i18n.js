/* Vela interface strings.
 *
 * The panel follows the Windows display language. A local tool that speaks
 * English on an Italian desktop reads as a foreign object, and the user never
 * chose a language — Windows already knows it.
 *
 * Adding a language means adding one object below. Anything missing falls back
 * to English rather than showing a raw key.
 */
window.VelaStrings = (function () {
  var en = {
    'home.heading': 'What do you want to do?',
    'home.placeholder': 'Find my Minecraft config…',
    'home.hotkey': '{key} to open anytime',
    'home.hotkeyTaken': '{key} is taken by another app — use the tray icon',

    'thinking.title': 'Thinking',
    'thinking.detail': 'Understanding your request',

    'action.back': 'Back',
    'action.open': 'Open',
    'action.copy': 'Copy',
    'action.opened': 'Opened',
    'action.copied': 'Copied',
    'action.failed': 'Failed',
    'action.download': 'Download',
    'action.pause': 'Pause',
    'action.retry': 'Try Again',
    'action.confirm': 'Create',
    'action.doOpen': 'Open',
    'action.cancel': 'Cancel',
    'action.cancelled': 'Cancelled',
    'action.create': 'Create',
    'action.setupAI': 'Set up AI',
    'action.openLogs': 'Open Logs',
    'action.showDetails': 'Show details',

    'view.model': 'Local AI',
    'view.settings': 'Settings',
    'view.rules': 'Rules',
    'view.history': 'History',
    'view.diagnostics': 'Diagnostics',

    'settings.shortcut': 'Shortcut',
    'settings.shortcutSub': 'Opens Vela from anywhere',
    'settings.startup': 'Start with Windows',
    'settings.startupSub': 'Vela waits quietly in the tray',
    'settings.desktopShortcut': 'Desktop shortcut',
    'settings.desktopShortcutSub': 'Also adds it to the Start Menu',
    'settings.reduceMotion': 'Reduce motion',
    'settings.reduceMotionSub': 'Less animation, same behaviour',
    'settings.closeAway': 'Close when I click away',
    'settings.closeAwaySub': 'Off keeps the panel on screen',
    'settings.contrast': 'Higher contrast',
    'settings.contrastSub': 'Stronger surfaces and edges',
    'settings.keepLoaded': 'Keep AI loaded',
    'settings.keepLoadedSub': 'Instant answers, more memory in use',
    'settings.lowMemory': 'Low-memory mode',
    'settings.lowMemorySub': 'Always use the lightest AI',
    'settings.history': 'Keep history',
    'settings.historySub': 'Stored on this PC only',
    'settings.privacy': 'Vela works locally. Nothing leaves this PC.',

    'model.heading': 'Local AI',
    'rules.empty': 'No rules yet.',
    'history.empty': 'Nothing yet.',

    'state.STARTING': 'Starting',
    'state.DETECTING_HARDWARE': 'Reading your hardware',
    'state.SELECTING_MODEL': 'Choosing your AI',
    'state.DOWNLOADING_MODEL': 'Downloading AI',
    'state.VERIFYING_MODEL': 'Verifying AI',
    'state.LOADING_MODEL': 'Preparing AI',
    'state.READY': 'Ready',
    'state.THINKING': 'Thinking',
    'state.PLANNING': 'Preparing actions',
    'state.GUARDRAIL_CHECK': 'Checking safety',
    'state.WAITING_FOR_CONFIRMATION': 'Waiting for you',
    'state.EXECUTING': 'Working',
    'state.VERIFYING': 'Verifying',
    'state.COMPLETED': 'Done',
    'state.FAILED': 'Something went wrong',
    'state.FALLBACK': 'Switching AI',
    'state.CANCELLED': 'Cancelled'
  };

  var it = {
    'home.heading': 'Cosa vuoi fare?',
    'home.placeholder': 'Trova la config di Minecraft…',
    'home.hotkey': '{key} per aprire in qualsiasi momento',
    'home.hotkeyTaken': '{key} è occupata da un altra app — usa l icona nella barra',

    'thinking.title': 'Sto pensando',
    'thinking.detail': 'Sto capendo la tua richiesta',

    'action.back': 'Indietro',
    'action.open': 'Apri',
    'action.copy': 'Copia',
    'action.opened': 'Aperto',
    'action.copied': 'Copiato',
    'action.failed': 'Non riuscito',
    'action.download': 'Scarica',
    'action.pause': 'Pausa',
    'action.retry': 'Riprova',
    'action.confirm': 'Crea',
    'action.doOpen': 'Apri',
    'action.cancel': 'Annulla',
    'action.cancelled': 'Annullato',
    'action.create': 'Crea',
    'action.setupAI': 'Configura AI',
    'action.openLogs': 'Apri i log',
    'action.showDetails': 'Mostra dettagli',

    'view.model': 'AI locale',
    'view.settings': 'Impostazioni',
    'view.rules': 'Regole',
    'view.history': 'Cronologia',
    'view.diagnostics': 'Diagnostica',

    'settings.shortcut': 'Scorciatoia',
    'settings.shortcutSub': 'Apre Vela da qualsiasi punto',
    'settings.startup': 'Avvia con Windows',
    'settings.startupSub': 'Vela resta in attesa nella barra',
    'settings.desktopShortcut': 'Collegamento sul desktop',
    'settings.desktopShortcutSub': 'Lo aggiunge anche al menu Start',
    'settings.reduceMotion': 'Riduci le animazioni',
    'settings.reduceMotionSub': 'Meno movimento, stesso comportamento',
    'settings.closeAway': 'Chiudi quando clicco altrove',
    'settings.closeAwaySub': 'Disattivato lascia il pannello a schermo',
    'settings.contrast': 'Contrasto più alto',
    'settings.contrastSub': 'Superfici e bordi più marcati',
    'settings.keepLoaded': 'Tieni l AI caricata',
    'settings.keepLoadedSub': 'Risposte immediate, più memoria occupata',
    'settings.lowMemory': 'Modalità memoria ridotta',
    'settings.lowMemorySub': 'Usa sempre l AI più leggera',
    'settings.history': 'Conserva la cronologia',
    'settings.historySub': 'Salvata solo su questo PC',
    'settings.privacy': 'Vela lavora in locale. Niente esce da questo PC.',

    'model.heading': 'AI locale',
    'rules.empty': 'Ancora nessuna regola.',
    'history.empty': 'Ancora niente.',

    'state.STARTING': 'Avvio',
    'state.DETECTING_HARDWARE': 'Sto leggendo il tuo hardware',
    'state.SELECTING_MODEL': 'Sto scegliendo la tua AI',
    'state.DOWNLOADING_MODEL': 'Scaricamento AI',
    'state.VERIFYING_MODEL': 'Verifica AI',
    'state.LOADING_MODEL': 'Preparazione AI',
    'state.READY': 'Pronto',
    'state.THINKING': 'Sto pensando',
    'state.PLANNING': 'Preparo le azioni',
    'state.GUARDRAIL_CHECK': 'Controllo di sicurezza',
    'state.WAITING_FOR_CONFIRMATION': 'Aspetto te',
    'state.EXECUTING': 'Sto lavorando',
    'state.VERIFYING': 'Sto verificando',
    'state.COMPLETED': 'Fatto',
    'state.FAILED': 'Qualcosa è andato storto',
    'state.FALLBACK': 'Cambio AI',
    'state.CANCELLED': 'Annullato'
  };

  var tables = { en: en, it: it };

  return {
    forLocale: function (locale) {
      var code = String(locale || 'en').toLowerCase().split(/[-_]/)[0];
      var table = tables[code] || en;
      return function (key, vars) {
        var s = table[key] !== undefined ? table[key] : en[key];
        if (s === undefined) return key;
        if (vars) {
          Object.keys(vars).forEach(function (k) {
            s = s.replace('{' + k + '}', vars[k]);
          });
        }
        return s;
      };
    },
    available: Object.keys(tables)
  };
})();
