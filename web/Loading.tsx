import { say } from './text'

const Lines = ({widths}: {widths: number[]}) => widths.map((width, i) => <i className="sk" key={i} style={{width: width + '%'}}/>)

/** Stands where something is still being read. It draws nothing for the first moment, so what comes at once does not flash. */
export const Loading = ({label = say('읽는 중…'), lines = [92, 84, 60]}: {label?: string; lines?: number[]}) =>
  <div className="loading" role="status"><span className="visually-hidden">{label}</span><Lines widths={lines}/></div>

/** Turns on a file while it is on its way to the server. */
export const Uploading = ({name}: {name: string}) => <i className="uploading" role="progressbar" aria-label={say('{name} 올리는 중', {name})}/>

/** A conversation still being read, with the message box in its place. */
export const LoadingChat = () => <><div className="chat-stage"><div className="chat"><div><div className="loading" role="status">
  <span className="visually-hidden">{say('대화를 읽는 중')}</span><i className="sk me"/><Lines widths={[92, 84, 96, 60]}/><i className="sk me short"/><Lines widths={[88, 94, 72]}/></div></div></div></div>
  <div className="ccol"><div><div className="cbox waits"/></div></div></>
