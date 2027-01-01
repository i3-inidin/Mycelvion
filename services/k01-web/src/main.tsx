// Starts the application: connects it with K01 and with the browser, and shows it.

import { createRoot } from "react-dom/client";

import { aboutThis } from "./adapters/browser/page.ts";
import { placesOfTab } from "./adapters/browser/places.ts";
import { tab, whenBack, whenTold } from "./adapters/browser/tab.ts";
import { apiAt } from "./adapters/k01/api.ts";
import { K01Assistant } from "./adapters/k01/assistant.ts";
import { K01Halts } from "./adapters/k01/halts.ts";
import { K01Post } from "./adapters/k01/post.ts";
import { K01Sessions } from "./adapters/k01/sessions.ts";
import { Access } from "./domain/access/access.ts";
import { languageFor, ownLanguageOf, textsOf } from "./languages/languages.ts";
import { Application } from "./views/application.tsx";
import { Broken } from "./views/broken.tsx";
import { Language } from "./views/language.ts";

const place = document.getElementById("application");
if (place === null) {
  throw new Error("the page has no place for the application");
}
const language = languageFor(navigator.languages);
const texts = textsOf(language);
document.documentElement.lang = language;

const sessions = new K01Sessions(location.origin);
const access = new Access(sessions, tab);
const origin = { proof: sessions.proof, area: () => access.area() };
const api = apiAt(location.origin, origin, () => {
  access.watch.wake();
});
const ownLanguage = ownLanguageOf(navigator.languages);
const root = createRoot(place);
root.render(
  <Language value={texts}>
    <Application
      about={aboutThis()}
      access={access}
      assistant={new K01Assistant(api, ownLanguage)}
      halts={new K01Halts(api)}
      places={placesOfTab()}
      post={new K01Post(api, ownLanguage)}
    />
  </Language>,
);

let isBroken = false;

/**
 * After a fault of the application nobody knows what the page still shows rightly, so it says that
 * it cannot go on. Extensions of the browser put their own scripts into pages; their faults are
 * none of ours.
 */
function giveUp(fault: unknown): void {
  const isOurs = fault instanceof Error && fault.stack?.includes(import.meta.url) === true;
  if (isOurs && !isBroken) {
    isBroken = true;
    root.render(
      <Language value={texts}>
        <Broken />
      </Language>,
    );
  }
}
window.addEventListener("error", (event) => {
  giveUp(event.error);
});
window.addEventListener("unhandledrejection", (event) => {
  giveUp(event.reason);
});

// Somebody who goes back gets the page as they have left it, but the session may have changed.
window.addEventListener("pageshow", (event) => {
  if (event.persisted) {
    void access.enter();
  }
});
// Timers stand still while a device sleeps, and slow down while nobody sees the tab.
whenBack(() => {
  access.comeBack();
});
whenTold((news) => {
  access.hear(news);
});
void access.enter();
