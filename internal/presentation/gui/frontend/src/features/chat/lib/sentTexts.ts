import type { ChatMessageDTO } from '@/shared/api/types';
import { pluginOfAuthor } from '@/shared/lib/pluginMessages';
import { splitBrowserContext } from './parseBrowserContext';

/** The texts that the user wrote in a chat, oldest first, without repeats in a row. */
export function sentTexts(messages: ChatMessageDTO[]): string[] {
  const texts: string[] = [];
  for (const message of messages) {
    if (message.author_kind !== 'human' || pluginOfAuthor(message.author_id)) continue;
    const text = splitBrowserContext(message.content).note.trim();
    if (text && text !== texts[texts.length - 1]) texts.push(text);
  }
  return texts;
}
