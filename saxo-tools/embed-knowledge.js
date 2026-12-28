const https = require('https');
const { required, database } = require('./settings');
const pool = database();
const OPENAI_API_KEY = required('OPENAI_API_KEY');
if (process.env.ALLOW_EMBEDDING_UPLOAD !== 'yes') {
  throw new Error('Embedding upload requires explicit opt-in');
}

const BATCH_SIZE = 20; // embeddings per API call
const DELAY_MS = 500;  // delay between batches (rate limit)

function getEmbeddings(texts) {
  return new Promise((resolve, reject) => {
    const body = JSON.stringify({
      model: 'text-embedding-3-large',
      input: texts,
      dimensions: 3072
    });
    const options = {
      hostname: 'api.openai.com',
      path: '/v1/embeddings',
      method: 'POST',
      headers: {
        'Authorization': 'Bearer ' + OPENAI_API_KEY,
        'Content-Type': 'application/json',
        'Content-Length': Buffer.byteLength(body)
      }
    };
    const req = https.request(options, res => {
      const chunks = [];
      res.on('data', d => chunks.push(d));
      res.on('end', () => {
        try {
          const json = JSON.parse(Buffer.concat(chunks).toString());
          if (json.error) { reject(new Error('Embedding request failed')); return; }
          resolve(json.data.map(d => d.embedding));
        } catch(e) { reject(e); }
      });
    });
    req.on('error', reject);
    req.write(body);
    req.end();
  });
}

function sleep(ms) { return new Promise(r => setTimeout(r, ms)); }

async function main() {
  const res = await pool.query(`
    SELECT id, title, raw_text, summary
    FROM knowledge
    WHERE id NOT IN (SELECT knowledge_id FROM knowledge_embeddings)
    ORDER BY id
  `);

  const total = res.rows.length;
  console.log(`📚 Found ${total} entries without embeddings`);

  if (total === 0) {
    console.log('✅ All entries already have embeddings!');
    await pool.end();
    return;
  }

  let processed = 0;
  let errors = 0;
  const startTime = Date.now();

  for (let i = 0; i < res.rows.length; i += BATCH_SIZE) {
    const batch = res.rows.slice(i, i + BATCH_SIZE);

    const texts = batch.map(row => {
      let text = '';
      if (row.title) text += row.title.replace(/^=/, '') + '\n';
      if (row.summary) {
        try {
          const s = JSON.parse(row.raw_text.replace(/^=/, ''));
          text += (s.summary || s.title || '').substring(0, 800);
        } catch(e) {
          text += row.summary.substring(0, 800);
        }
      } else {
        text += row.raw_text.replace(/^=/, '').substring(0, 800);
      }
      return text.trim() || row.title || 'unknown';
    });

    try {
      const embeddings = await getEmbeddings(texts);

      for (let j = 0; j < batch.length; j++) {
        const row = batch[j];
        const embedding = embeddings[j];
        const vectorStr = '[' + embedding.join(',') + ']';

        await pool.query(`
          INSERT INTO knowledge_embeddings (knowledge_id, embedding, embedding_vec)
          VALUES ($1, $2, $3::vector)
        `, [row.id, vectorStr, vectorStr]);

        processed++;
      }

      const elapsed = ((Date.now() - startTime) / 1000).toFixed(0);
      const pct = ((processed / total) * 100).toFixed(1);
      const eta = processed > 0 ? Math.round((total - processed) * (Date.now() - startTime) / processed / 1000) : '?';
      process.stdout.write(`\r✅ ${processed}/${total} (${pct}%) | elapsed: ${elapsed}s | ETA: ${eta}s | errors: ${errors}   `);

    } catch(e) {
      console.error(`\n❌ Batch ${i}-${i+BATCH_SIZE} failed`);
      errors++;
      if (errors > 10) {
        console.error('Too many errors, stopping');
        break;
      }
    }

    if (i + BATCH_SIZE < res.rows.length) {
      await sleep(DELAY_MS);
    }
  }

  console.log(`\n\n✅ Done! Processed: ${processed}, Errors: ${errors}`);

  const verify = await pool.query('SELECT COUNT(*) FROM knowledge_embeddings');
  console.log(`📊 Total embeddings in DB: ${verify.rows[0].count}`);

  await pool.end();
}

main().catch(e => {
  console.error('Embedding process stopped');
  pool.end();
  process.exit(1);
});
