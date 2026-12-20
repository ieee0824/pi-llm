"""All models have the same input/output format. No multi-hop training examples."""
from kin_model import KinWM,mx
from train import nn
from kin_data import local,rels
from mlx.utils import tree_flatten
from pathlib import Path
import random
dest=Path('ja/mix4')
dest.mkdir(exist_ok=True)
def model(tag,seed):
    mx.random.seed(seed+{'A':0,'O':810,'L':1721,'P':2531}[tag])
    m=KinWM()
    if tag=='A':
        for layer in m.layers:
            layer.gate=nn.Linear(8,88,bias=False)
            layer.up=nn.Linear(8,88,bias=False)
            layer.down=nn.Linear(88,8,bias=False)
    assert sum(p.size for _,p in tree_flatten(m.parameters()))==(12164 if tag=='A' else 4484)
    return m
def pools(tag):
    if tag=='A':return local()
    fact=rels['OLP'.index(tag)]
    return [[r for r in pool if r[2]==fact] for pool in local()]
def filename(tag,seed):
    return str(dest/f'{tag}_{seed}.safetensors')
