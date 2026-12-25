// The page that asks who you are, if the app has accounts.
const form = document.getElementById('sign-in'), problem = document.getElementById('problem');

form.addEventListener('submit', async (e) => {
  e.preventDefault();
  const button = form.querySelector('button'), { name, password } = form.elements;
  problem.textContent = '';
  button.disabled = true;
  try {
    const res = await fetch('api/session', { method: 'POST', body: JSON.stringify({ name: name.value, password: password.value }) });
    if (res.ok) return location.reload(); // the same address shows the app now, and the same map
    const text = (await res.text()).trim();
    problem.textContent = `${text[0].toUpperCase()}${text.slice(1)}.`;
    password.select();
  } catch {
    problem.textContent = 'The server is not answering.';
  }
  button.disabled = false;
});
