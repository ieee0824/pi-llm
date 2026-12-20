"""Two interleaved groups, two passes. Export separately after training."""
import os
os.environ["PI_LLM_WM"]="1"
from experiment import WM
from train import train, STEPS, dataset, B, T

model = WM(2)
model.groups = 2
train(model, STEPS, True)
print('Strictly causal loss on first validation batch:',model(dataset[:B],T,1).item())
