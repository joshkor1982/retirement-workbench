# Security

Army Retirement Workbench holds some of the most sensitive records a person has:
medical history, finances, and service documents. Security reports get
priority.

## Reporting a problem

Report privately through **Security > Report a vulnerability** on this
repository. Do not open a public issue. Include the steps to reproduce and the
version (`arw -version`). You should hear back within a week.

## How the app protects your data

- **Local only.** The server listens on `127.0.0.1` by default. Nothing on your
  network can reach it.
- **No accounts, no cloud.** Your data lives in one folder on your computer,
  readable only by your user account (folders `0700`, files `0600`).
- **Hostile web pages are refused.** Every change must come from the app's own
  pages (`Sec-Fetch-Site` and `Origin` checks). Requests addressed to any host
  other than localhost are refused, which blocks DNS rebinding.
- **Uploads cannot run as the app.** Only PDFs and images display in the
  browser. Anything else downloads, sandboxed.
- **Outbound traffic is opt-in, and limited to an approved list.** ARW contacts
  the internet only for a feature you use, and refuses any server that is not
  in the table below. The list is in `outbound.go`, and a test fails if the
  code contacts anything else.
- **The Advisor cannot delete on its own.** It deletes only when your own
  question asks for a deletion, so text inside a document cannot talk it into
  erasing your data.

## Every server ARW can contact

Any server you contact can see your internet address.

| Feature | Server | Run by | What it receives |
|---|---|---|---|
| Housing | `www.realtor.com`, photos from `rdcpix.com` | Realtor.com, US | Your destination ZIP code and filters |
| Map pictures | `tile.openstreetmap.org` | OpenStreetMap Foundation, UK | The part of the map on screen |
| Map pictures | `basemap.nationalmap.gov`, `hazards.fema.gov` | USGS and FEMA, US government | The part of the map on screen |
| Shops, parks, agents and lenders nearby | `overpass-api.de` | OpenStreetMap volunteers, Germany | The area you are searching |
| Population, schools, crime | `tigerweb.geo.census.gov`, `nces.ed.gov`, `api.usa.gov` | US government | The area you are searching |
| ZIP code lookup | `api.zippopotam.us` | Zippopotam.us, a free public service | The ZIP code |
| Weather | `api.open-meteo.com`, `geocoding-api.open-meteo.com` | Open-Meteo, Switzerland | The places you enter in Settings |
| Federal jobs | `data.usajobs.gov` | US government | Your search, and the email and key you registered |
| Other jobs | `api.adzuna.com` | Adzuna, UK | Your search and your key |
| Defense contractor jobs | `myworkdayjobs.com`, `boards-api.greenhouse.io`, `api.lever.co` | Job sites the contractors use, US | Your search words, for the sites on `myworkdayjobs.com`. The other two send their full job list, which ARW searches on your computer. |

The Advisor is separate. It runs the Claude or ChatGPT app you installed, which
contacts that company. It receives your question and a summary of your app data,
and the medical analysis also reads the PDFs you uploaded for it.

Links that open another website, such as LinkedIn, go there only when you click.

## Known limits

- **There is no login.** Anyone who can use your computer account can open the
  app. If you run the container, keep the port on `127.0.0.1` or put a login
  proxy in front of it.
- **Advisor questions leave your computer.** They go to Anthropic or OpenAI,
  under that company's terms, along with a summary of your app data.
