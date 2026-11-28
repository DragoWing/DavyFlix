import type { MessageFormatElement } from "react-intl";

/**
 * DavyFlix fork: the generated catalogs in `src/locales/` name the product
 * "Silo" (and the odd "Vio"). They are regenerated on every translations sync,
 * so instead of editing them this rewrites the product name in each message's
 * literal text when a catalog loads, in every language.
 *
 * Mentions of things that really are Silo's stay: the Silo mobile apps, Silo's
 * push relay and marker service, and the Silo maintainers who review plugins.
 */
export const PRODUCT_NAME = "DavyFlix";

/** Messages whose subject is a Silo-run service or Silo's own review process. */
const KEPT_MESSAGE_PREFIXES = ["web.notifications.pushPrivacy.", "web.admin.plugins."];

/** Phrases kept as written (tested on the text from the product name onward). */
const KEPT_PHRASE =
  /^(?:Silo(?:['’]s)?\s+(?:own\s+|phone\s+)?apps?\b|Silo-[Aa]pps?\b|Silo(?:['’]s)?\s+(?:open-source\s+|push\s+)?relay\b|Silo Push Relay|Silo(?:['’]s)? marker service|Silo maintain|Silo project|Silo['’]s sign-in screens|Silo Media)/;

const PRODUCT_WORD = /\b(?:Silo|Vio|SILO|VIO)\b/g;

export function rebrandText(text: string): string {
  return text.replace(PRODUCT_WORD, (match, offset: number) =>
    KEPT_PHRASE.test(text.slice(offset)) ? match : PRODUCT_NAME,
  );
}

function rebrandElements(elements: MessageFormatElement[]): void {
  for (const element of elements as unknown as Array<Record<string, unknown>>) {
    // type 0 is a literal; plural/select options and tags nest further elements.
    if (element.type === 0 && typeof element.value === "string") {
      element.value = rebrandText(element.value);
    }
    if (Array.isArray(element.children)) {
      rebrandElements(element.children as MessageFormatElement[]);
    }
    const options = element.options as
      | Record<string, { value: MessageFormatElement[] }>
      | undefined;
    if (options && typeof options === "object") {
      for (const option of Object.values(options)) {
        if (Array.isArray(option?.value)) rebrandElements(option.value);
      }
    }
  }
}

const rebranded = new WeakSet<object>();

/** Rewrites a loaded catalog in place (once) and returns it. */
export function rebrandMessages<T extends Partial<Record<string, MessageFormatElement[]>>>(
  messages: T,
): T {
  if (rebranded.has(messages)) return messages;
  rebranded.add(messages);
  for (const [id, elements] of Object.entries(messages)) {
    if (!elements || KEPT_MESSAGE_PREFIXES.some((prefix) => id.startsWith(prefix))) continue;
    rebrandElements(elements);
  }
  return messages;
}
