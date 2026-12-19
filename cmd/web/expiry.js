for (const input of document.querySelectorAll('input[name="days"]')) {
  const output = input.form.querySelector('output');
  function update() {
    const days = input.value === '' ? Number(input.placeholder) : input.valueAsNumber;
    const date = new Date();
    date.setUTCDate(date.getUTCDate() + days);
    output.textContent = input.validity.valid && date.getUTCFullYear() <= 9999
      ? 'Expires ' + date.toISOString().slice(0, 10) + ' UTC'
      : 'Enter a positive whole number of days within year 9999.';
  }
  input.addEventListener('input', update);
  update();
}
