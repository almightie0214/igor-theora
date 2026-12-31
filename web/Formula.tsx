import temml from 'temml'
import 'temml/dist/Temml-Local.css'

/** A formula as MathML, which the browser draws itself. One that cannot be read stays as it was written. */
export default function Formula({text, display}: {text: string; display: boolean}) {
  try {
    // Without trust it makes no link, picture or style of its own from the text.
    const drawn = <span className={display ? 'formula' : undefined} dangerouslySetInnerHTML={{__html: temml.renderToString(text, {displayMode: display, throwOnError: true})}}/>
    return display ? drawn : <span className="formula-in">{drawn}</span>
  } catch (e) { return <code title={String(e)}>{text}</code> }
}
