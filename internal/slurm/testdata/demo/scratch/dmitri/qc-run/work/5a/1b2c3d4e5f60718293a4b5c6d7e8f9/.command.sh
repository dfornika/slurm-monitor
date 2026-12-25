#!/bin/bash -ue
spades.py \
    --threads 8 \
    --memory 7 \
    --careful \
    -1 S07_R1.fastq.gz \
    -2 S07_R2.fastq.gz \
    -o spades
cp spades/contigs.fasta S07.contigs.fa
