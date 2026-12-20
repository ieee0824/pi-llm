"""Fetch a fixed selection from Aozora Bunko's extended UTF-8 index."""
from pathlib import Path
import csv, zipfile, io, re, subprocess, hashlib, json, time, unicodedata
from collections import defaultdict
out=Path('build/hundred')
titles="""吾輩は猫である 坊っちゃん 草枕 三四郎 それから 門 彼岸過迄 行人 こころ 道草 明暗 夢十夜 虞美人草 二百十日 倫敦塔 文鳥 斜陽 人間失格 津軽 走れメロス 富嶽百景 お伽草紙 ヴィヨンの妻 女生徒 正義と微笑 パンドラの匣 銀河鉄道の夜 風の又三郎 注文の多い料理店 セロ弾きのゴーシュ グスコーブドリの伝記 よだかの星 どんぐりと山猫 羅生門 鼻 蜘蛛の糸 河童 杜子春 地獄変 藪の中 侏儒の言葉 或阿呆の一生 山月記 李陵 名人伝 悟浄出世 檸檬 伊豆の踊子 高野聖 夜叉ヶ池 蒲団 破戒 春 夜明け前 千曲川のスケッチ 田舎教師 銀の匙 たけくらべ 蟹工船 暗夜行路 小僧の神様 城の崎にて 雁 高瀬舟 山椒大夫 舞姫 山の音 セメント樽の中の手紙 銭形平次捕物控 人間椅子 怪人二十面相 少年探偵団 二銭銅貨 心理試験 Ｄ坂の殺人事件 屋根裏の散歩者 孤島の鬼 パノラマ島奇談 ドグラ・マグラ 瓶詰地獄 斜坑 風立ちぬ 菜穂子 美しい村 野菊の墓 恩讐の彼方に 父帰る 真珠夫人 宮本武蔵 三国志 新書太閤記 海底軍艦 海野十三敗戦日記 地球要塞 火星兵団 宇宙尖兵 地底戦車の怪人 十八時の音楽浴 空中軍艦未来戦 怪星ガン 金属人間 火星探険 科学者とあたま 茶わんの湯 どんぐり 柿の種""".split()
def selection():
    z=zipfile.ZipFile(out/'index.zip')
    groups=defaultdict(list)
    for row in csv.DictReader(io.StringIO(z.read(z.namelist()[0]).decode('utf-8-sig'))):
        groups[row['作品ID']].append(row)
    for title in titles:
        found=[]
        for k,rows in groups.items():
            r=rows[0]
            if r['作品名']!=title or r['文字遣い種別']!='新字新仮名':continue
            if len(rows)!=1 or r['役割フラグ']!='著者' or r['人物著作権フラグ']!='なし' or r['作品著作権フラグ']!='なし':continue
            url=r['テキストファイルURL']
            if not re.fullmatch(r'https://www\.aozora\.gr\.jp/cards/\d+/files/[\w-]+\.zip',url):continue
            found.append(dict(id=k,title=title,subtitle=r['副題'],author=r['姓']+r['名'],url=url,card=r['図書カードURL']))
        yield from sorted(found,key=lambda r:r['id'])[:(4 if title in ('宮本武蔵','三国志','夜明け前','新書太閤記') else 1)]

def clean(path):
    with zipfile.ZipFile(path) as z:
        raw=z.read(next(n for n in z.namelist() if n.endswith('.txt')))
    s=raw.decode('cp932').replace('\r','')
    s=re.split(r'^底本[：:]|^入力[：:]',s,flags=re.M)[0]
    sections=re.split('^-{10,} *$',s,maxsplit=2,flags=re.M)
    s=sections[-1] if len(sections)==3 else s.split('\n\n',1)[-1]
    s=re.sub('※?［＃[^］]*］|《[^》]*》|｜','',s)
    s=unicodedata.normalize('NFC',s)
    return '\n'.join(re.sub(r'\s+','',line) for line in s.splitlines() if len(line.strip())>2)
if __name__=='__main__':
    (out/'books').mkdir(parents=True,exist_ok=True)
    manifest=[]
    for item in selection():
        path=out/'books'/(item['id']+'.zip')
        if not path.exists():
            time.sleep(.35)
            if subprocess.call(['curl','-fsS','--max-time','18','--retry','1',item['url'],'-o',str(path)+'.tmp']):continue
            Path(str(path)+'.tmp').replace(path)
        text=clean(path)
        item.update(chars=len(text.replace('\n','')),sha256=hashlib.sha256(path.read_bytes()).hexdigest(),
                    split='test' if item['title'] in ['文鳥','風の又三郎','鼻','茶わんの湯','女生徒'] else 'train')
        (out/'books'/(item['id']+'.txt')).write_text(text)
        manifest.append(item)
        print(len(manifest),item['title'],item['chars'],flush=True)
        (out/'sources.json').write_text(json.dumps(manifest,ensure_ascii=False,indent=2))
