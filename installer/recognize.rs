//! Theora's private TinyASR process. No sockets or audio files, just two pipes.
use std::io::{self, BufRead, Read, Write};
use tinyasr::{Event, Models, Session, Transcription, Word, lid};

type Result<T> = std::result::Result<T, Box<dyn std::error::Error>>;
const VAD: &str = "silero_vad.onnx";
const LANGS: [&str; 4] = ["ko", "en", "ja", "zh"];

fn load(code: &str) -> Result<Models> {
    let file = match code {
        "ko" => "ko.tzf",
        "ja" => "ja.tzf",
        "en" => "en-ru-uk.tzf",
        "zh" | "zh-Hant" => "zh.tzf",
        _ => return Err("unsupported speech language".into()),
    };
    let mut model = Models::load_file(file, VAD)?;
    model.set_threads(std::thread::available_parallelism()?.get().min(4));
    Transcription::new(&model, code, tinyasr::DEFAULT_BEAM)?;
    Ok(model)
}

fn detector() -> Result<lid::Model> {
    let mut lid = lid::Model::from_bytes(&std::fs::read("tinylid.bin")?)?;
    lid.set_vad(&std::fs::read(VAD)?)?;
    Ok(lid)
}

fn transcript(model: &Models, code: &str, hint: &str, pcm: &[f32]) -> Result<String> {
    let mut file = Transcription::new(model, code, tinyasr::DEFAULT_BEAM)?;
    file.set_context(&[(hint, 2.0)], tinyasr::DEFAULT_CONTEXT_SCORE);
    file.push(pcm);
    file.finish();
    let mut text = String::new();
    append(&mut text, file.flatten());
    Ok(text)
}

fn append(text: &mut String, words: impl IntoIterator<Item = Word>) {
    for word in words {
        if !word.join && !text.is_empty() {
            text.push(' ');
        }
        text.push_str(&word.text);
    }
}

fn answer(out: &mut impl Write, text: &str) -> Result<()> {
    out.write_all(&(text.len() as u32).to_le_bytes())?;
    out.write_all(text.as_bytes())?;
    out.flush()?;
    Ok(())
}

fn samples(bytes: &[u8]) -> Vec<f32> {
    bytes
        .chunks_exact(2)
        .map(|b| i16::from_le_bytes([b[0], b[1]]) as f32 / 32768.0)
        .collect()
}

fn listen<'a>(model: &'a Models, code: &str, hint: &str) -> Result<Session<'a>> {
    let mut session = Session::new(model, code, Default::default())?;
    session.set_context(&[(hint, 2.0)], tinyasr::DEFAULT_CONTEXT_SCORE);
    Ok(session)
}

// This stream only paints a preview. The full recording gets its own final pass.
fn preview(
    input: &mut impl Read,
    output: &mut impl Write,
    model: &mut Models,
    code: &mut String,
    lid: Option<&lid::Model>,
    hint: &str,
) -> Result<()> {
    let mut session = listen(model, code, hint)?;
    let (mut committed, mut shown) = (String::new(), String::new());
    // Never display another utterance's language before the first identification.
    let mut identified = lid.is_none();
    let mut history = Vec::new();
    let mut checks = [(1, 0.85), (2, 0.75), (5, 0.6), (10, 0.6), (20, 0.6)]
        .into_iter()
        .peekable();
    answer(output, "")?;
    loop {
        let chunk = read(input, 64 << 10)?;
        if chunk.is_empty() {
            return answer(output, "");
        }
        let pcm = samples(&chunk);
        let mut next = pcm.as_slice();
        if let (Some(lid), Some(&(seconds, threshold))) = (lid, checks.peek()) {
            history.extend_from_slice(&pcm);
            if history.len() >= seconds * 16000 {
                checks.next();
                if let Some((language, confidence)) = lid.detect(&history, &LANGS)
                    && confidence >= if identified { threshold } else { 0.4 }
                {
                    // A first guess may be revised; require stronger evidence to switch again.
                    identified = true;
                    if language != *code {
                        drop(session);
                        *model = load(&language)?;
                        *code = language;
                        session = listen(model, code, hint)?;
                        committed.clear();
                        shown.clear();
                        next = &history;
                    }
                }
            }
        }
        for event in session.push(next) {
            match event {
                Event::Commit(words) => {
                    append(&mut committed, words);
                    shown.clone_from(&committed);
                }
                Event::Partial { open, tail } => {
                    shown.clone_from(&committed);
                    append(&mut shown, open.into_iter().chain(tail));
                }
                Event::Replace(words) => {
                    committed.clear();
                    append(&mut committed, words);
                    shown.clone_from(&committed);
                }
                Event::Eou { .. } => (),
            }
        }
        // For uncertain speech don't keep the entire preview hidden while waiting for another check.
        answer(
            output,
            if identified || history.len() >= 32000 {
                &shown
            } else {
                ""
            },
        )?;
    }
}

// A little-endian byte count followed by UTF-8 or signed 16-bit mono PCM.
fn read(input: &mut impl Read, limit: usize) -> Result<Vec<u8>> {
    let mut size = [0; 4];
    input.read_exact(&mut size)?;
    let n = u32::from_le_bytes(size) as usize;
    if n > limit {
        return Err("speech message too large".into());
    }
    let mut data = vec![0; n];
    input.read_exact(&mut data)?;
    Ok(data)
}

fn main() -> Result<()> {
    let mut args = std::env::args().skip(1);
    let mode = args.next().ok_or("missing language")?;
    if mode == "check" {
        detector()?;
        for lang in LANGS {
            load(lang)?;
        }
        return Ok(());
    }
    let lid = (mode == "auto").then(detector).transpose()?;
    let fallback = if lid.is_some() {
        args.next().ok_or("missing fallback")?
    } else {
        mode
    };
    let mut code = fallback.clone();
    let mut model = load(&code)?;
    let mut input = io::stdin().lock();
    let mut output = io::stdout().lock();
    output.write_all(b"ASR2")?;
    output.flush()?;
    while !input.fill_buf()?.is_empty() {
        let hint = String::from_utf8(read(&mut input, 1024)?)?;
        let bytes = read(&mut input, 25 << 20)?;
        if bytes.is_empty() {
            preview(
                &mut input,
                &mut output,
                &mut model,
                &mut code,
                lid.as_ref(),
                &hint,
            )?;
            continue;
        }
        let pcm = samples(&bytes);
        if let Some(lid) = &lid {
            let next = lid
                .detect(&pcm, &LANGS)
                .filter(|(_, p)| *p >= 0.4)
                .map_or_else(|| fallback.clone(), |(lang, _)| lang);
            if next != code {
                drop(model);
                model = load(&next)?;
                code = next;
            }
        }
        let text = transcript(&model, &code, &hint, &pcm)?;
        answer(&mut output, &text)?;
    }
    Ok(())
}
