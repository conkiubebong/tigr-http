// Golden vector generator for httparse. Run: cargo run --release -- ../cases.tsv > ../httparse.tsv
use std::fs;

fn hex(b: &[u8]) -> String {
    b.iter().map(|x| format!("{:02x}", x)).collect()
}

fn unhex(s: &str) -> Vec<u8> {
    (0..s.len() / 2).map(|i| u8::from_str_radix(&s[2 * i..2 * i + 2], 16).unwrap()).collect()
}

fn hdrs(h: &[httparse::Header]) -> String {
    h.iter()
        .map(|x| format!("{}={}", x.name.to_ascii_lowercase(), hex(x.value)))
        .collect::<Vec<_>>()
        .join(",")
}

fn main() {
    let path = std::env::args().nth(1).unwrap();
    let text = fs::read_to_string(path).unwrap();
    for line in text.lines() {
        let p: Vec<&str> = line.split('\t').collect();
        let (name, kind) = (p[0], p[1]);
        let data = unhex(p.get(2).copied().unwrap_or(""));
        let mut headers = [httparse::EMPTY_HEADER; 100];
        if kind == "resp" {
            let mut r = httparse::Response::new(&mut headers);
            match r.parse(&data) {
                Ok(httparse::Status::Complete(n)) => println!(
                    "{}\tok|{}|{}|{}|{}|{}",
                    name,
                    r.code.unwrap(),
                    hex(r.reason.unwrap_or("").as_bytes()),
                    r.version.unwrap(),
                    n,
                    hdrs(r.headers)
                ),
                Ok(httparse::Status::Partial) => println!("{}\tpartial", name),
                Err(e) => println!("{}\terr:{:?}", name, e),
            }
        } else {
            let mut r = httparse::Request::new(&mut headers);
            match r.parse(&data) {
                Ok(httparse::Status::Complete(n)) => println!(
                    "{}\tok|{}|{}|{}|{}|{}",
                    name,
                    r.method.unwrap(),
                    hex(r.path.unwrap().as_bytes()),
                    r.version.unwrap(),
                    n,
                    hdrs(r.headers)
                ),
                Ok(httparse::Status::Partial) => println!("{}\tpartial", name),
                Err(e) => println!("{}\terr:{:?}", name, e),
            }
        }
    }
}
