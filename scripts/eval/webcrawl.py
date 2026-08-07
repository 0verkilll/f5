#!/usr/bin/env python3
# Copyright 2026 0verkilll
# SPDX-License-Identifier: MIT
"""Crawl JPEGs from a list of sites for F5 detection at scale.

For each site it fetches the homepage (and any same-site links found, up to a cap),
extracts every JPEG URL, de-proxies known CDN resize patterns to the ORIGINAL
(F5 cannot survive a proxy resize, so crops are useless), downloads up to CAP
images per site, and records provenance. A separate `f5 scan` pass then scores
them; join provenance+results for a master CSV.

Usage:
  webcrawl.py --out /data/webcrawl --cap 40 --workers 16 [--sites sites.txt]
"""
import argparse
import csv
import hashlib
import os
import re
import sys
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor

HDR = {"User-Agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) "
       "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120 Safari/537.36",
       "Referer": "https://www.google.com/"}

# ~100 diverse sites. Mix of news, photo/image hosts, forums, blogs, wikis,
# sports, tech, gov — favoring places where raw (un-recompressed) JPEGs may live,
# since those are where embedded F5 could actually survive.
SITES = """
https://apnews.com/ https://www.foxnews.com/ https://www.nbcnews.com/ https://www.bbc.com/news
https://www.npr.org/ https://www.cnn.com/ https://www.reuters.com/ https://www.theguardian.com/us
https://www.aljazeera.com/ https://www.dw.com/en/ https://www.france24.com/en/ https://abcnews.go.com/
https://www.cbsnews.com/ https://www.usatoday.com/ https://www.latimes.com/ https://www.politico.com/
https://thehill.com/ https://www.newsweek.com/ https://time.com/ https://www.forbes.com/
https://www.bloomberg.com/ https://www.economist.com/ https://nypost.com/ https://www.chicagotribune.com/
https://www.theverge.com/ https://techcrunch.com/ https://arstechnica.com/ https://www.wired.com/
https://www.engadget.com/ https://gizmodo.com/ https://mashable.com/ https://www.cnet.com/
https://www.tomshardware.com/ https://www.pcmag.com/ https://www.digitaltrends.com/ https://lifehacker.com/
https://www.flickr.com/explore https://500px.com/popular https://unsplash.com/ https://www.pexels.com/
https://pixabay.com/ https://imgur.com/ https://www.deviantart.com/ https://www.behance.net/
https://www.smugmug.com/ https://commons.wikimedia.org/wiki/Main_Page https://en.wikipedia.org/wiki/Main_Page
https://archive.org/ https://www.espn.com/ https://www.skysports.com/ https://bleacherreport.com/
https://www.nasa.gov/ https://www.si.com/ https://www.goal.com/en-us https://www.cbssports.com/
https://www.nationalgeographic.com/ https://www.smithsonianmag.com/ https://www.atlasobscura.com/
https://petapixel.com/ https://www.dpreview.com/ https://fstoppers.com/ https://iso.500px.com/
https://www.popphoto.com/ https://www.outdoorphotographer.com/ https://www.boston.com/
https://www.huffpost.com/ https://www.vox.com/ https://www.businessinsider.com/ https://www.axios.com/
https://www.vice.com/en https://www.buzzfeednews.com/ https://www.dailymail.co.uk/ https://www.mirror.co.uk/
https://www.thesun.co.uk/ https://www.independent.co.uk/ https://www.telegraph.co.uk/ https://metro.co.uk/
https://www.rollingstone.com/ https://pitchfork.com/ https://variety.com/ https://www.hollywoodreporter.com/
https://deadline.com/ https://www.eonline.com/ https://people.com/ https://www.tmz.com/
https://kotaku.com/ https://www.ign.com/ https://www.gamespot.com/ https://www.polygon.com/
https://www.autoblog.com/ https://www.motortrend.com/ https://jalopnik.com/ https://www.caranddriver.com/
https://www.allrecipes.com/ https://www.foodnetwork.com/ https://www.seriouseats.com/ https://www.bonappetit.com/
https://www.architecturaldigest.com/ https://www.dezeen.com/ https://www.designboom.com/ https://www.curbed.com/
https://www.nature.com/ https://www.scientificamerican.com/ https://www.livescience.com/ https://phys.org/
""".split()


def original_of(u):
    m = re.search(r'[?&]url=([^&]+)', u)
    if m:
        return urllib.parse.unquote(m.group(1))
    m = re.search(r'/resizer/[^/]+/\d+x\d+/(.+)$', u)
    if m:
        return "https://" + m.group(1)
    if 'ichef.bbci.co.uk' in u:
        return re.sub(r'/news/\d+/', '/news/1536/', u)
    # generic resize params -> drop them
    u = re.sub(r'([?&])(w|width|h|height|resize|fit|q|quality)=[^&]+', r'\1', u)
    return u


def fetch(url, timeout=25):
    try:
        return urllib.request.urlopen(urllib.request.Request(url, headers=HDR), timeout=timeout).read()
    except Exception:
        return None


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--out", required=True)
    ap.add_argument("--cap", type=int, default=40, help="max images per site")
    ap.add_argument("--workers", type=int, default=16)
    ap.add_argument("--sites", default="", help="optional newline site list file")
    args = ap.parse_args()

    sites = SITES
    if args.sites:
        sites = [s.strip() for s in open(args.sites) if s.strip()]
    imgdir = os.path.join(args.out, "img")
    os.makedirs(imgdir, exist_ok=True)

    # 1) per-site: fetch homepage, extract + de-proxy + dedup JPEG URLs
    def site_urls(site):
        html = fetch(site)
        if not html:
            return site, []
        try:
            html = html.decode("utf-8", "ignore")
        except Exception:
            return site, []
        urls = set(re.findall(r'https?://[^"\'\\ )]+?\.(?:jpg|jpeg)', html, re.I))
        norm = {}
        for u in urls:
            if any(x in u.lower() for x in ('logo', 'icon', 'sprite', 'avatar', 'placeholder', 'favicon')):
                continue
            o = original_of(u)
            norm[re.sub(r'/\d+x\d+/', '/', o)] = o  # dedup near-variants
        return site, list(norm.values())[:args.cap * 3]

    print("fetching homepages...", file=sys.stderr)
    jobs = []
    with ThreadPoolExecutor(max_workers=args.workers) as ex:
        for site, us in ex.map(site_urls, sites):
            host = urllib.parse.urlparse(site).netloc
            for u in us:
                jobs.append((host, u))
            print(f"  {host:32} {len(us)} jpgs", file=sys.stderr)

    # 2) download with provenance + per-site cap
    per_site = {}
    prov = {}

    def dl(job):
        host, u = job
        if per_site.get(host, 0) >= args.cap:
            return None
        d = fetch(u, timeout=20)
        if not d or len(d) < 2500 or d[:2] != b'\xff\xd8':
            return None
        h = hashlib.md5(u.encode()).hexdigest()[:16]
        p = os.path.join(imgdir, h + ".jpg")
        with open(p, "wb") as f:
            f.write(d)
        return (os.path.abspath(p), host, u)

    print("\ndownloading...", file=sys.stderr)
    with ThreadPoolExecutor(max_workers=args.workers) as ex:
        for res in ex.map(dl, jobs):
            if res:
                path, host, u = res
                per_site[host] = per_site.get(host, 0) + 1
                prov[path] = (host, u)

    with open(os.path.join(args.out, "provenance.csv"), "w", newline="") as f:
        w = csv.writer(f)
        w.writerow(["path", "site", "url"])
        for p, (h, u) in prov.items():
            w.writerow([p, h, u])
    from collections import Counter
    c = Counter(h for h, _ in prov.values())
    print(f"\ndownloaded {len(prov)} JPEGs from {len(c)} sites -> {imgdir}", file=sys.stderr)
    print(f"  provenance.csv written; per-site (top): {dict(c.most_common(8))}", file=sys.stderr)


if __name__ == "__main__":
    main()
