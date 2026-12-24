import type { NextWord } from './conversation'
import { Icon } from './icons'
import { hideSecrets } from './Secret'
import { say } from './text'

/** Leaves out the block at the end of an answer that says how to go on, also while it is only begun. The server takes it out of an answer that has ended. */
export function withoutNext(text: string) {
  const at = text.search(/(?:^|\n)(?:```next[ \t\r]*(?:\n(?:(?!```)[^])*(?:```\s*)?)?|`{1,3}(?:n(?:ex?)?)?)$/), before = text.slice(0, at)
  // A fence that ends a block of code begins none.
  return at < 0 || (before.match(/^```/gm)?.length ?? 0) % 2 ? text : before
}

/** What the person may want to say next. It goes in the message box, where they can still change it. */
export const NextWords = ({words, take}: {words: NextWord[]; take: (word: NextWord) => void}) =>
  <div className="next-words" role="group" aria-label={say('이어서 할 말')}>{words.map((word, i) => <button type="button" key={i} title={word.apart ? say('하던 일과 별개라 새 대화에서 시작합니다') : undefined} onClick={() => take(word)}>
    {word.apart && <Icon name="plus"/>}<span>{hideSecrets(word.text)}</span></button>)}</div>
