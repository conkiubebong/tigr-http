// Reference for tigr_http.multipart: Rust multer 3 reads every case of cases.tsv.
// Usage: cargo run --release -- ../cases.tsv ../multer.tsv
use std::fmt::Write as _;
use std::io::Write as _;

fn hex(b: &[u8]) -> String {
    let mut s = String::new();
    for x in b {
        write!(s, "{:02x}", x).unwrap();
    }
    s
}

fn unhex(s: &str) -> Vec<u8> {
    (0..s.len() / 2).map(|i| u8::from_str_radix(&s[2 * i..2 * i + 2], 16).unwrap()).collect()
}

#[tokio::main(flavor = "current_thread")]
async fn main() {
    let args: Vec<String> = std::env::args().collect();
    let text = std::fs::read_to_string(&args[1]).unwrap();
    let mut out = std::fs::File::create(&args[2]).unwrap();
    for line in text.lines() {
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        let p: Vec<&str> = line.split('\t').collect();
        let body = if p.len() > 2 { unhex(p[2]) } else { Vec::new() };
        writeln!(out, "{}", p[0]).unwrap();
        let stream = futures_util::stream::once(async move { Result::<bytes::Bytes, std::io::Error>::Ok(bytes::Bytes::from(body)) });
        let mut mp = multer::Multipart::new(stream, p[1].to_string());
        let mut end = "END";
        loop {
            match mp.next_field().await {
                Ok(None) => break,
                Ok(Some(field)) => {
                    let name = field.name().unwrap_or("").to_string();
                    let file = field.file_name().unwrap_or("").to_string();
                    let ct = field.content_type().map(|m| m.to_string()).unwrap_or_default();
                    match field.bytes().await {
                        Ok(d) => writeln!(out, "P\t{}\t{}\t{}\t{}", hex(name.as_bytes()), hex(file.as_bytes()), hex(ct.as_bytes()), hex(&d)).unwrap(),
                        Err(_) => {
                            end = "ERR";
                            break;
                        }
                    }
                }
                Err(_) => {
                    end = "ERR";
                    break;
                }
            }
        }
        writeln!(out, "{}", end).unwrap();
    }
}