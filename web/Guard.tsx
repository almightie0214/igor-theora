import { Component, type ReactNode } from 'react'
import { errorText } from './api'
import { IconButton } from './icons'
import { ErrorBand } from './Panel'
import { say } from './text'

interface Props {
  name: string; children: ReactNode
  /** What the part shows. When that changes the part is drawn again. */
  of?: string
  /** Closes what lies over the screen. */
  close?: () => void
  /** Puts the words where they can be read when nothing else of the page is left. */
  page?: (words: ReactNode) => ReactNode
}

/** Keeps an error in drawing one part of the screen from taking the others with it, and tells of it where the part was. */
export class Guard extends Component<Props, {of?: string; failed?: {error: unknown}}> {
  state: {of?: string; failed?: {error: unknown}} = {of: this.props.of}
  static getDerivedStateFromError = (error: unknown) => ({failed: {error}})
  static getDerivedStateFromProps = ({of}: Props, last: {of?: string}) => of === last.of ? null : {of, failed: undefined}
  render() {
    const {name, children, close, page} = this.props, {failed} = this.state
    if (!failed) return children
    const {error} = failed, words = <ErrorBand stage={name} text={say('이 부분을 그리지 못했습니다 · {error}', {error: errorText(error)})} source={error instanceof Error ? error.stack : undefined}>
      <button type="button" className="btn" onClick={() => location.reload()}>{say('화면 새로 고침')}</button>
      {close && <IconButton name="close" label={say('닫기')} onClick={close}/>}
    </ErrorBand>
    return page ? page(words) : words
  }
}
